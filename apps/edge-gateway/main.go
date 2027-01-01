package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

//go:embed index.html
var page []byte
var fleet = []string{"conveyor-001", "conveyor-002", "arm-001", "arm-002", "motor-001", "motor-002", "motor-003", "compressor-001", "packaging-001", "cooling-001"}

type site struct{ edge, cloud *sql.DB }

func open(path string) *sql.DB {
	d, e := sql.Open("sqlite3", path+"?_journal_mode=WAL&_synchronous=FULL&_busy_timeout=5000")
	check(e)
	d.SetMaxOpenConns(1)
	_, e = d.Exec("CREATE TABLE IF NOT EXISTS events(id TEXT PRIMARY KEY,seq INTEGER,machine TEXT,data TEXT,acked INTEGER DEFAULT 0, UNIQUE(machine,seq)); CREATE INDEX IF NOT EXISTS cycle ON events(seq,machine); CREATE INDEX IF NOT EXISTS queue ON events(acked,seq); CREATE TABLE IF NOT EXISTS settings(until INTEGER); INSERT INTO settings SELECT 0 WHERE NOT EXISTS(SELECT 1 FROM settings); CREATE TABLE IF NOT EXISTS runs(started INTEGER PRIMARY KEY, ended INTEGER, baseline INTEGER); CREATE TABLE IF NOT EXISTS cache(key TEXT PRIMARY KEY, data TEXT, fetched INTEGER)")
	check(e)
	return d
}
func check(e error) {
	if e != nil {
		panic(e)
	}
}
func count(d *sql.DB, q string) int64 { var n int64; check(d.QueryRow(q).Scan(&n)); return n }
func (s site) generate(now time.Time) {
	n := count(s.edge, "SELECT coalesce(max(seq),0)+1 FROM events")
	r := rand.New(rand.NewSource(42 + n))
	tx, e := s.edge.Begin()
	check(e)
	defer tx.Rollback()
	for i, m := range fleet {
		load := .65 + .2*math.Sin(float64(n)/12+float64(i)) + .06*r.Float64()
		temp := 32 + load*38 + float64(n%3600)/900
		if i == 5 && (n%90 >= 85 || injectUntil.Load() > now.Unix()) {
			temp = math.Max(82+load*4, temp+28)
		}
		status := "running"
		if temp > 80 {
			status = "warning"
		}
		id := fmt.Sprintf("demo-001/%s/%d", m, n)
		data, e := json.Marshal(map[string]any{"eventId": id, "schemaVersion": 1, "factoryId": "factory-001", "streamEpoch": "demo-001", "sequenceNumber": n, "correlationId": fmt.Sprint("cycle-", n), "timestamp": now.UTC(), "machineId": m, "temperature": temp, "vibration": load * 2, "rpm": int(load * 1800), "powerKw": load * 10, "operatingHours": float64(n) / 3600, "productionCount": n / 3, "status": status, "fault": status != "running", "synthetic": true})
		check(e)
		_, e = tx.Exec("INSERT INTO events(id,seq,machine,data) VALUES(?,?,?,?)", id, n, m, string(data))
		check(e)
	}
	check(tx.Commit())
}
func (s site) offline() bool { return count(s.edge, "SELECT until FROM settings") > time.Now().Unix() }
func (s site) syncBatch() error {
	if s.offline() {
		return nil
	}
	rows, e := s.edge.Query("SELECT id,seq,machine,data FROM events WHERE acked=0 ORDER BY seq,id LIMIT 40")
	if e != nil {
		return e
	}
	defer rows.Close()
	tx, e := s.cloud.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var ids []string
	for rows.Next() {
		var id, m, data string
		var seq int64
		if e = rows.Scan(&id, &seq, &m, &data); e != nil {
			return e
		}
		if _, e = tx.Exec("INSERT INTO events(id,seq,machine,data) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING", id, seq, m, data); e != nil {
			return e
		}
		ids = append(ids, id)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	ack, e := s.edge.Begin()
	if e != nil {
		return e
	}
	defer ack.Rollback()
	for _, id := range ids {
		if _, e = ack.Exec("UPDATE events SET acked=1 WHERE id=?", id); e != nil {
			return e
		}
	}
	return ack.Commit()
}
func linkMode(until, pending int64) string {
	if until > time.Now().Unix() || down.Load() {
		return "OFFLINE"
	}
	if pending > int64(len(fleet)) || (pending > 0 && time.Now().Unix()-lastUpload.Load() > 2) {
		return "RECOVERING"
	}
	return "ONLINE"
}
func (s site) status(w http.ResponseWriter, r *http.Request) {
	tx, e := s.edge.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	check(e)
	defer tx.Rollback()
	rows, e := tx.Query("SELECT data FROM events WHERE seq=(SELECT max(seq) FROM events) ORDER BY machine")
	check(e)
	defer rows.Close()
	machines := []json.RawMessage{}
	for rows.Next() {
		var data string
		check(rows.Scan(&data))
		machines = append(machines, json.RawMessage(data))
	}
	check(rows.Err())
	var accepted, pending int64
	var high, until, missing int64
	check(tx.QueryRow("SELECT (SELECT count(*) FROM events),(SELECT count(*) FROM events WHERE acked=0),(SELECT coalesce(max(seq),0) FROM events)").Scan(&accepted, &pending, &high))
	check(tx.QueryRow("SELECT until FROM settings").Scan(&until))
	check(tx.QueryRow("SELECT coalesce(sum(gaps),0) FROM (SELECT max(seq)-count(*) gaps FROM events GROUP BY machine)").Scan(&missing))
	check(tx.Commit())
	mode := linkMode(until, pending)
	w.Header().Set("Content-Type", "application/json")

	stored := accepted - pending
	if s.cloud != nil {
		stored = count(s.cloud, "SELECT count(*) FROM events")
	}
	rate := throughput.Load()
	if time.Now().Unix()-lastUpload.Load() > 2 || mode == "OFFLINE" {
		rate = 0
	}
	json.NewEncoder(w).Encode(map[string]any{
		"generated": int64(len(fleet)) * high, "workerRestarts": restarts.Load(),
		"brokerPaused": brokerPausedUntil.Load() > time.Now().Unix(), "mode": mode,
		"pending": pending, "accepted": accepted, "stored": stored, "machines": machines,
		"duplicates": duplicates.Load(), "rejected": rejected.Load(), "uploadMs": float64(latency.Load()) / 1000,
		"batch": rate, "freeBytes": available(), "remote": s.cloud == nil, "lastSeen": lastSeen.Load(),
		"until": until, "missing": missing, "started": started, "reordered": reordered.Load(),
		"uploadPercentiles": uploads.percentiles(),
	})
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	flush := tracing(ctx)
	configure()
	s := site{edge: open("edge.db")}
	defer s.edge.Close()
	role := os.Getenv("ROLE")
	addr := "127.0.0.1:8080"
	if role != "" {
		addr = ":8080"
		c := s.broker(role == "simulator")
		link = c
		defer c.Disconnect(500)
		if role == "simulator" {
			s.simulate(ctx, c)
			return
		}
	} else {
		s.cloud = open("cloud.db")
		defer s.cloud.Close()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			s.worker(ctx, role != "")
		}
	}()
	// Tracing dependencies register debug pages on the default mux.
	mux := http.NewServeMux()
	if _, err := os.Stat("/web/index.html"); err == nil {
		mux.Handle("GET /", http.FileServer(http.Dir("/web")))
	} else {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { w.Write(page) })
	}
	mux.HandleFunc("GET /summary", s.summary)
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		diagnostics(w)
		p := uploads.percentiles()
		fmt.Fprintf(w, "nexus_reordered_total %d\nnexus_upload_window_seconds{quantile=\"0.5\"} %f\nnexus_upload_window_seconds{quantile=\"0.95\"} %f\nnexus_upload_window_seconds{quantile=\"0.99\"} %f\n", reordered.Load(), p[0]/1000, p[1]/1000, p[2]/1000)
		fmt.Fprintf(w, "nexus_pending %d\nnexus_accepted %d\nnexus_duplicates_total %d\nnexus_rejected_total %d\nnexus_upload_seconds %f\nnexus_free_bytes %d\n", count(s.edge, "SELECT count(*) FROM events WHERE acked=0"), count(s.edge, "SELECT count(*) FROM events"), duplicates.Load(), rejected.Load(), float64(latency.Load())/1e6, available())
	})
	mux.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		cycles, _ := strconv.Atoi(r.URL.Query().Get("cycles"))
		if cycles <= 0 {
			cycles = 180
		}
		rows, e := s.edge.Query("SELECT data FROM events WHERE seq>(SELECT max(seq) FROM events)-? ORDER BY seq,machine", min(cycles, 900))
		check(e)
		defer rows.Close()
		data := []json.RawMessage{}
		for rows.Next() {
			var raw string
			check(rows.Scan(&raw))
			data = append(data, json.RawMessage(raw))
		}
		check(rows.Err())
		json.NewEncoder(w).Encode(data)
	})
	mux.HandleFunc("GET /runs", func(w http.ResponseWriter, r *http.Request) {
		rows, e := s.edge.Query("SELECT started,ended,baseline FROM runs ORDER BY started DESC LIMIT 20")
		check(e)
		defer rows.Close()
		data := [][3]int64{}
		for rows.Next() {
			var run [3]int64
			check(rows.Scan(&run[0], &run[1], &run[2]))
			data = append(data, run)
		}
		check(rows.Err())
		json.NewEncoder(w).Encode(data)
	})
	mux.HandleFunc("GET /assistant", s.assistant)
	mux.HandleFunc("GET /anomalies", func(w http.ResponseWriter, r *http.Request) {
		points := []evidence{}
		for _, v := range s.window("", 30, true) {
			points = append(points, cite(v))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(points)
	})
	mux.HandleFunc("GET /maintenance/{id}", s.maintenance)
	mux.HandleFunc("GET /reconcile", s.reconcile)
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /score", s.scores)
	mux.HandleFunc("GET /status", s.status)
	mux.HandleFunc("POST /{action}", func(w http.ResponseWriter, r *http.Request) {
		var until int64
		switch r.PathValue("action") {
		case "restart-worker":
			select {
			case restartWorker <- true:
			default:
			}
			w.WriteHeader(204)
			return
		case "restart-gateway":
			if role == "" {
				http.Error(w, "The Go-only sandbox has no supervisor to restart it", 409)
				return
			}
			w.WriteHeader(204)
			// Exit without cleanup, like a crash. Compose restarts on failure and the
			// committed SQLite rows are all that survives.
			time.AfterFunc(200*time.Millisecond, func() { os.Exit(3) })
			return
		case "reorder":
			if role == "" {
				http.Error(w, "Reordering needs the HTTP upload path", 409)
				return
			}
			reorder.Store(true)
			w.WriteHeader(204)
			return
		case "pause-broker":
			brokerPausedUntil.Store(time.Now().Unix() + 12)
			w.WriteHeader(204)
			return
		case "inject":
			if link == nil {
				injectUntil.Store(time.Now().Unix() + 20)
			} else {
				token := link.Publish(topic+"/inject", 1, false, "spike")
				if !token.WaitTimeout(2*time.Second) || token.Error() != nil {
					http.Error(w, "broker unavailable", 503)
					return
				}
			}
			w.WriteHeader(204)
			return
		case "replay":
			_, err := s.edge.Exec("UPDATE events SET acked=0 WHERE seq=(SELECT max(seq) FROM events WHERE acked=1)")
			check(err)
			w.WriteHeader(204)
			return
		case "outage":
			until = time.Now().Unix() + 60
		case "restore":
		default:
			http.NotFound(w, r)
			return
		}
		now := time.Now().Unix()
		_, e := s.edge.Exec("UPDATE runs SET ended=? WHERE ended>?", now, now)
		check(e)
		if until > 0 {
			_, e = s.edge.Exec("INSERT OR REPLACE INTO runs SELECT ?,?,count(*) FROM events", now, until)
			check(e)
		}
		_, e = s.edge.Exec("UPDATE settings SET until=?", until)
		check(e)
		w.WriteHeader(204)
	})
	log.Print("NEXUS http://127.0.0.1:8080")
	server := http.Server{Addr: addr, Handler: http.NewCrossOriginProtection().Handler(mux), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Print(err)
			stop()
		}
	}()
	<-ctx.Done()
	timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server.Shutdown(timeout)
	<-done
	flush(timeout)
}
