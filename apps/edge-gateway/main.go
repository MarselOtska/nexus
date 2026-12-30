package main

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"log"
	"math"
	"math/rand"
	"net/http"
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
	_, e = d.Exec("CREATE TABLE IF NOT EXISTS events(id TEXT PRIMARY KEY,seq INTEGER,machine TEXT,data TEXT,acked INTEGER DEFAULT 0, UNIQUE(machine,seq)); CREATE INDEX IF NOT EXISTS queue ON events(acked,seq); CREATE TABLE IF NOT EXISTS settings(until INTEGER); INSERT INTO settings SELECT 0 WHERE NOT EXISTS(SELECT 1 FROM settings)")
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
		if i == 5 && n%90 >= 85 {
			temp += 28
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
func (s site) status(w http.ResponseWriter, r *http.Request) {
	rows, e := s.edge.Query("SELECT data FROM events WHERE seq=(SELECT max(seq) FROM events) ORDER BY machine")
	check(e)
	defer rows.Close()
	machines := []json.RawMessage{}
	for rows.Next() {
		var data string
		check(rows.Scan(&data))
		machines = append(machines, json.RawMessage(data))
	}
	check(rows.Err())
	pending := count(s.edge, "SELECT count(*) FROM events WHERE acked=0")
	mode := "ONLINE"
	if s.offline() {
		mode = "OFFLINE"
	} else if pending > 0 {
		mode = "RECOVERING"
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"mode": mode, "pending": pending, "accepted": count(s.edge, "SELECT count(*) FROM events"), "stored": count(s.cloud, "SELECT count(*) FROM events"), "machines": machines})
}
func main() {
	s := site{open("edge.db"), open("cloud.db")}
	go func() {
		for {
			s.generate(time.Now())
			if e := s.syncBatch(); e != nil {
				log.Print(e)
			}
			time.Sleep(time.Second)
		}
	}()
	http.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { w.Write(page) })
	http.HandleFunc("GET /status", s.status)
	http.HandleFunc("POST /{action}", func(w http.ResponseWriter, r *http.Request) {
		var until int64
		switch r.PathValue("action") {
		case "outage":
			until = time.Now().Unix() + 60
		case "restore":
		default:
			http.NotFound(w, r)
			return
		}
		_, e := s.edge.Exec("UPDATE settings SET until=?", until)
		check(e)
		w.WriteHeader(204)
	})
	log.Print("NEXUS http://127.0.0.1:8080")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", http.NewCrossOriginProtection().Handler(http.DefaultServeMux)))
}
