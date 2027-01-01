package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"
)

const cloudAPI = "http://api:8080"

func fetch(ctx context.Context, path string, out any) error {
	req, e := http.NewRequestWithContext(ctx, "GET", cloudAPI+path, nil)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("TOKEN"))
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("%s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

type maintenanceRecord struct {
	MachineId string    `json:"machineId"`
	Performed time.Time `json:"performed"`
	Notes     string    `json:"notes"`
}

// refreshMaintenance copies the cloud's simulated records into the edge cache so
// the drawer still works during an outage.
func (s site) refreshMaintenance(ctx context.Context) error {
	records := []maintenanceRecord{}
	if e := fetch(ctx, "/api/v1/maintenance", &records); e != nil {
		return e
	}
	raw, e := json.Marshal(records)
	if e != nil {
		return e
	}
	_, e = s.edge.ExecContext(ctx, "INSERT OR REPLACE INTO cache VALUES('maintenance',?,?)", string(raw), time.Now().Unix())
	return e
}
func (s site) cachedMaintenance() (records []maintenanceRecord, fetched int64) {
	var raw string
	if s.edge.QueryRow("SELECT data,fetched FROM cache WHERE key='maintenance'").Scan(&raw, &fetched) == nil {
		check(json.Unmarshal([]byte(raw), &records))
	}
	return
}
func (s site) maintenance(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !slices.Contains(fleet, id) {
		http.NotFound(w, r)
		return
	}
	records, fetched := s.cachedMaintenance()
	source := "edge cache"
	if s.cloud == nil && !s.offline() && time.Now().Unix()-fetched > 60 && s.refreshMaintenance(r.Context()) == nil {
		records, fetched = s.cachedMaintenance()
		source = "cloud"
	}
	records = slices.DeleteFunc(records, func(m maintenanceRecord) bool { return m.MachineId != id })
	if records == nil {
		records = []maintenanceRecord{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"source": source, "fetched": fetched, "records": records})
}

// reconcile compares counts and high-water marks. The edge snapshot comes first, so
// everything it lists as acknowledged must already be in the cloud. The full ID
// comparison lives in scripts/reconcile.py.
func (s site) reconcile(w http.ResponseWriter, r *http.Request) {
	if s.cloud == nil && s.offline() {
		http.Error(w, "The simulated link is down. Restore it to compare both ledgers.", 503)
		return
	}
	type ledger struct {
		Machine string `json:"machine"`
		Edge    int64  `json:"edge"`
		Acked   int64  `json:"acked"`
		Cloud   int64  `json:"cloud"`
		Missing int64  `json:"missing"`
	}
	read := func() []ledger {
		rows, e := s.edge.QueryContext(r.Context(), "SELECT machine,count(*),sum(acked) FROM events GROUP BY machine ORDER BY machine")
		check(e)
		defer rows.Close()
		out := []ledger{}
		for rows.Next() {
			var l ledger
			check(rows.Scan(&l.Machine, &l.Edge, &l.Acked))
			out = append(out, l)
		}
		check(rows.Err())
		return out
	}
	rows := read()
	stored := map[string][2]int64{}
	if s.cloud != nil {
		found, e := s.cloud.QueryContext(r.Context(), "SELECT machine,count(*),max(seq)-count(*) FROM events GROUP BY machine")
		check(e)
		defer found.Close()
		for found.Next() {
			var id string
			var v [2]int64
			check(found.Scan(&id, &v[0], &v[1]))
			stored[id] = v
		}
		check(found.Err())
	} else {
		var remote []struct {
			Machine         string
			Stored, Missing int64
		}
		if e := fetch(r.Context(), "/api/v1/synchronization/status", &remote); e != nil {
			http.Error(w, "Cloud ledger unavailable", 503)
			return
		}
		for _, m := range remote {
			stored[m.Machine] = [2]int64{m.Stored, m.Missing}
		}
	}
	var edge, acked, cloud, missing, lost int64
	for i := range rows {
		l := &rows[i]
		l.Cloud, l.Missing = stored[l.Machine][0], stored[l.Machine][1]
		edge, acked, cloud, missing = edge+l.Edge, acked+l.Acked, cloud+l.Cloud, missing+l.Missing
		lost += max(0, l.Acked-l.Cloud)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"checkedAt": time.Now().UTC().Format(time.RFC3339), "edge": edge, "acked": acked, "cloud": cloud,
		"pending": edge - acked, "lost": lost, "missing": missing, "matched": lost == 0 && missing == 0, "machines": rows,
	})
}

type service struct {
	Name   string  `json:"name"`
	State  string  `json:"state"`
	Detail string  `json:"detail"`
	Ms     float64 `json:"ms"`
}

// health probes each dependency in parallel. The anomaly service is optional.
func (s site) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	probe := func(url string) error {
		req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
		if e != nil {
			return e
		}
		res, e := client.Do(req)
		if e != nil {
			return fmt.Errorf("unreachable")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return fmt.Errorf("%s", res.Status)
		}
		return nil
	}
	checks := []struct {
		name, detail string
		optional     bool
		run          func() error
	}{
		{"Edge ledger", "SQLite WAL", false, func() error { return s.edge.PingContext(ctx) }},
		{"MQTT broker", "Mosquitto", false, func() error {
			if link == nil || !link.IsConnectionOpen() {
				return fmt.Errorf("disconnected")
			}
			return nil
		}},
		{"Operations API", "ASP.NET Core and PostgreSQL", false, func() error { return probe(cloudAPI + "/health/ready") }},
		{"Anomaly service", "FastAPI, optional profile", true, func() error { return probe("http://anomaly:8000/health") }},
	}
	if s.cloud != nil {
		checks = checks[:1]
	}
	out := make([]service, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Go(func() {
			start := time.Now()
			out[i] = service{c.name, "healthy", c.detail, 0}
			if e := c.run(); e != nil {
				out[i].State, out[i].Detail = "unavailable", c.detail+": "+e.Error()
				if c.optional {
					out[i].State = "disabled"
				}
			}
			out[i].Ms = float64(time.Since(start).Microseconds()) / 1000
		})
	}
	wg.Wait()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
