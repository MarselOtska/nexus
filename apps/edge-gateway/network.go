package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"log"
	"math/rand"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

const topic = "nexus/synthetic/v1"

var duplicates, rejected, lastUpload, latency, lastSeen, throughput atomic.Int64
var down atomic.Bool
var brokerPausedUntil, restarts atomic.Int64
var restartWorker = make(chan bool, 1)
var injectUntil atomic.Int64
var link mqtt.Client
var client = &http.Client{Timeout: 5 * time.Second}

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
	maxPending, _ := strconv.ParseInt(os.Getenv("MAX_PENDING"), 10, 64)
	if maxPending < 10 {
		maxPending = 100000
	}
	if available() < 64<<20 || count(s.edge, "SELECT count(*) FROM events WHERE acked=0")+10 > maxPending {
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
			batch := pending(s.edge, 10)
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
	batch := pending(s.edge, 40)
	if len(batch) == 0 {
		return nil
	}
	started := time.Now()
	body, e := json.Marshal(batch)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", "http://api:8080/api/v1/telemetry/batches", bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("TOKEN"))
	req.Header.Set("Content-Type", "application/json")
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
	lastUpload.Store(time.Now().Unix())
	throughput.Store(int64(len(reply.Accepted)))
	if len(ids) > 0 {
		return fmt.Errorf("%d unacknowledged samples", len(ids))
	}
	return nil
}
func (s site) worker(ctx context.Context, remote bool) {
	delay := time.Second
	for ctx.Err() == nil {
		var err error
		if !remote {
			s.generate(time.Now())
			err = s.syncBatch()
		} else if !s.offline() {
			err = s.upload(ctx)
		}
		down.Store(err != nil)
		if err != nil {
			log.Print(err)
			delay = min(15*time.Second, delay*2)
		} else {
			delay = time.Second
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
