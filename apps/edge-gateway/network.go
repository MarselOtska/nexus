package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"log"
	"math/rand"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const topic = "nexus/synthetic/v1"

var duplicates, rejected, lastUpload, latency, lastSeen, throughput atomic.Int64
var down atomic.Bool
var brokerPausedUntil, restarts atomic.Int64
var restartWorker = make(chan bool, 1)
var injectUntil, reordered atomic.Int64
var reorder atomic.Bool
var started = time.Now().Unix()
var uploads window
var batchSize, interval = 40, time.Second
var link mqtt.Client
var client = &http.Client{Timeout: 5 * time.Second}

// configure applies the isolated benchmark profile. The demo leaves these unset.
func configure() {
	number := func(key string, low, high, fallback int) int {
		if n, e := strconv.Atoi(os.Getenv(key)); e == nil && n >= low && n <= high {
			return n
		}
		return fallback
	}
	batchSize = number("UPLOAD_BATCH", 1, 100, 40)
	interval = time.Duration(number("UPLOAD_INTERVAL_MS", 1, 60000, 1000)) * time.Millisecond
	if size := number("FLEET_SIZE", 1, 1000, 0); size > 0 {
		fleet = make([]string, size)
		for i := range fleet {
			fleet[i] = fmt.Sprintf("fixture-%04d", i)
		}
	}
}

// window keeps the latest upload round trips for percentile estimates.
type window struct {
	sync.Mutex
	values []int64
	next   int
}

func (l *window) add(v int64) {
	l.Lock()
	defer l.Unlock()
	if len(l.values) < 256 {
		l.values = append(l.values, v)
		return
	}
	l.values[l.next] = v
	l.next = (l.next + 1) % 256
}

// percentiles returns nearest-rank p50, p95 and p99 in milliseconds.
func (l *window) percentiles() [3]float64 {
	l.Lock()
	sorted := slices.Sorted(slices.Values(l.values))
	l.Unlock()
	var out [3]float64
	for i, p := range []int{50, 95, 99} {
		if n := len(sorted); n > 0 {
			out[i] = float64(sorted[(n*p+99)/100-1]) / 1000
		}
	}
	return out
}

type sample struct {
	EventId, MachineId, FactoryId, StreamEpoch, CorrelationId, Status     string
	SequenceNumber                                                        int64
	SchemaVersion                                                         int
	Synthetic, Fault                                                      bool
	Timestamp                                                             time.Time
	Temperature, Vibration, Rpm, PowerKw, OperatingHours, ProductionCount *float64
}

func (v sample) valid() bool {
	for p, max := range map[*float64]float64{v.Temperature: 200, v.Vibration: 100, v.Rpm: 20000, v.PowerKw: 1000, v.OperatingHours: 1e9, v.ProductionCount: 1e15} {
		if p == nil || *p < 0 || *p > max {
			return false
		}
	}
	return v.SequenceNumber > 0 && v.Synthetic && v.SchemaVersion == 1 && v.FactoryId == "factory-001" && v.StreamEpoch == "demo-001" && slices.Contains(fleet, v.MachineId) && v.EventId == fmt.Sprintf("demo-001/%s/%d", v.MachineId, v.SequenceNumber) && v.CorrelationId == fmt.Sprint("cycle-", v.SequenceNumber) && !v.Timestamp.IsZero() && v.Timestamp.Location() == time.UTC && ((v.Status == "warning" && v.Fault) || (v.Status == "running" && !v.Fault))
}
func pending(db *sql.DB, limit int) []json.RawMessage {
	rows, e := db.Query("SELECT data FROM events WHERE acked=0 ORDER BY seq,id LIMIT ?", limit)
	check(e)
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var data string
		check(rows.Scan(&data))
		out = append(out, json.RawMessage(data))
	}
	check(rows.Err())
	return out
}
func available() int64 {
	var stat syscall.Statfs_t
	if syscall.Statfs(".", &stat) != nil {
		return 0
	}
	return int64(stat.Bavail) * int64(stat.Bsize)
}
func (s site) receive(c mqtt.Client, m mqtt.Message) {
	if time.Now().Unix() < brokerPausedUntil.Load() {
		m.Ack()
		return
	}
	var batch []json.RawMessage
	if json.Unmarshal(m.Payload(), &batch) != nil || len(batch) != len(fleet) {
		rejected.Add(1)
		m.Ack()
		return
	}
	var cycle int64
	seen := map[string]bool{}
	for _, raw := range batch {
		var v sample
		if json.Unmarshal(raw, &v) != nil || !v.valid() || seen[v.MachineId] || (cycle != 0 && cycle != v.SequenceNumber) {
			rejected.Add(1)
			m.Ack()
			return
		}
		seen[v.MachineId] = true
		cycle = v.SequenceNumber
	}
	_, span := tracer.Start(context.Background(), "mqtt.receive", trace.WithAttributes(attribute.Int64("cycle", cycle), attribute.Int("events", len(batch))))
	defer span.End()
	maxPending, _ := strconv.ParseInt(os.Getenv("MAX_PENDING"), 10, 64)
	if maxPending < int64(len(fleet)) {
		maxPending = 100000
	}
	if available() < 64<<20 || count(s.edge, "SELECT count(*) FROM events WHERE acked=0")+int64(len(fleet)) > maxPending {
		log.Print("backpressure: retaining cycle at source")
		m.Ack()
		return
	}
	tx, err := s.edge.Begin()
	check(err)
	defer tx.Rollback()
	for _, raw := range batch {
		var v sample
		check(json.Unmarshal(raw, &v))
		result, e := tx.Exec("INSERT INTO events(id,seq,machine,data) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING", v.EventId, cycle, v.MachineId, string(raw))
		check(e)
		if n, _ := result.RowsAffected(); n == 0 {
			var previous string
			check(tx.QueryRow("SELECT data FROM events WHERE id=?", v.EventId).Scan(&previous))
			if previous != string(raw) {
				rejected.Add(1)
				m.Ack()
				return
			}
			duplicates.Add(1)
		}
	}
	check(tx.Commit())
	lastSeen.Store(time.Now().Unix())
	m.Ack()
	c.Publish(topic+"/ack", 1, false, strconv.FormatInt(cycle, 10))
}
func (s site) broker(sim bool) mqtt.Client {
	opts := mqtt.NewClientOptions().AddBroker("tcp://broker:1883").SetClientID("nexus-" + os.Getenv("ROLE")).SetAutoAckDisabled(true).SetConnectRetry(true)
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		if sim {
			c.Subscribe(topic+"/inject", 1, func(_ mqtt.Client, m mqtt.Message) { injectUntil.Store(time.Now().Unix() + 20); m.Ack() })
			c.Subscribe(topic+"/ack", 1, func(_ mqtt.Client, m mqtt.Message) {
				n, e := strconv.ParseInt(string(m.Payload()), 10, 64)
				if e == nil {
					_, e = s.edge.Exec("UPDATE events SET acked=1 WHERE seq=?", n)
					check(e)
				}
				m.Ack()
			})
		} else {
			c.Subscribe(topic, 1, s.receive)
		}
	})
	c := mqtt.NewClient(opts)
	c.Connect()
	return c
}
func (s site) simulate(ctx context.Context, c mqtt.Client) {
	for ctx.Err() == nil {
		if c.IsConnected() {
			if len(pending(s.edge, 1)) == 0 {
				s.generate(time.Now())
			}
			batch := pending(s.edge, len(fleet))
			if len(batch) > 0 {
				body, e := json.Marshal(batch)
				check(e)
				c.Publish(topic, 1, false, body)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
func (s site) upload(ctx context.Context) error {
	batch := pending(s.edge, batchSize)
	if reorder.Load() {
		// Wait for a full batch, then deliver its newer half before its older half.
		if len(batch) < batchSize {
			return nil
		}
		half := len(batch) / 2
		if e := s.send(ctx, batch[half:]); e != nil {
			return e
		}
		reorder.Store(false)
		reordered.Add(1)
		batch = batch[:half]
	}
	return s.send(ctx, batch)
}
func (s site) send(ctx context.Context, batch []json.RawMessage) (err error) {
	if len(batch) == 0 {
		return nil
	}
	ctx, span := tracer.Start(ctx, "edge.upload", trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attribute.Int("events", len(batch))))
	defer func() {
		if err != nil {
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}()
	started := time.Now()
	body, e := json.Marshal(batch)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", cloudAPI+"/api/v1/telemetry/batches", bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("TOKEN"))
	req.Header.Set("Content-Type", "application/json")
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("upload: %s", res.Status)
	}
	var reply struct {
		Accepted   []string
		Duplicates int64
		Rejected   []int
	}
	if e = json.NewDecoder(res.Body).Decode(&reply); e != nil {
		return e
	}
	ids := map[string]bool{}
	for _, raw := range batch {
		var v sample
		json.Unmarshal(raw, &v)
		ids[v.EventId] = true
	}
	tx, e := s.edge.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, id := range reply.Accepted {
		if !ids[id] {
			return fmt.Errorf("unexpected ack %q", id)
		}
		delete(ids, id)
		if _, e = tx.Exec("UPDATE events SET acked=1 WHERE id=?", id); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	duplicates.Add(reply.Duplicates)
	rejected.Add(int64(len(reply.Rejected)))
	latency.Store(time.Since(started).Microseconds())
	uploads.add(latency.Load())
	lastUpload.Store(time.Now().Unix())
	throughput.Store(int64(len(reply.Accepted)))
	if len(ids) > 0 {
		return fmt.Errorf("%d unacknowledged samples", len(ids))
	}
	return nil
}
func (s site) worker(ctx context.Context, remote bool) {
	delay, warmed := interval, false
	for ctx.Err() == nil {
		var err error
		if !remote {
			s.generate(time.Now())
			err = s.syncBatch()
		} else if !s.offline() {
			err = s.upload(ctx)
			if err == nil && !warmed {
				warmed = true
				if e := s.refreshMaintenance(ctx); e != nil {
					log.Print(e)
				}
			}
		}
		down.Store(err != nil)
		if err != nil {
			log.Print(err)
			delay = min(15*time.Second, max(delay, time.Second)*2)
		} else {
			delay = interval
		}
		wait := delay
		if err != nil {
			wait += time.Duration(rand.Intn(500)) * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-restartWorker:
			restarts.Add(1)
			return
		case <-time.After(wait):
		}
	}
}
