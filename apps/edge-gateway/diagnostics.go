package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"syscall"
	"time"
)

// A fixed read-only query over observation time. No user expressions or SQL.
func (s site) summary(w http.ResponseWriter, r *http.Request) {
	end := time.Now().UTC()
	rows, err := s.edge.QueryContext(r.Context(), `
 SELECT machine,count(*),sum(json_extract(data,'$.fault')),
 round(avg(json_extract(data,'$.powerKw')),2),round(max(json_extract(data,'$.temperature')),2),
 min(json_extract(data,'$.timestamp')),max(json_extract(data,'$.timestamp'))
 FROM events
 WHERE seq>(SELECT max(seq) FROM events)-1860 AND julianday(json_extract(data,'$.timestamp')) BETWEEN julianday(?) AND julianday(?)
 GROUP BY machine ORDER BY machine`, end.Add(-30*time.Minute).Format(time.RFC3339Nano), end.Format(time.RFC3339Nano))
	if err != nil {
		http.Error(w, "Summary unavailable", 503)
		return
	}
	defer rows.Close()
	type aggregate struct {
		Machine                   string
		Samples, Alerts           int
		MeanPower, MaxTemperature float64
		First, Last               string
	}
	out := []aggregate{}
	for rows.Next() {
		var a aggregate
		if err := rows.Scan(&a.Machine, &a.Samples, &a.Alerts, &a.MeanPower, &a.MaxTemperature, &a.First, &a.Last); err != nil {
			http.Error(w, "Unreadable sample", 500)
			return
		}
		out = append(out, a)
	}
	if rows.Err() != nil {
		http.Error(w, "Summary interrupted", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func diagnostics(w http.ResponseWriter) {
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) == nil {
		seconds := float64(usage.Utime.Nano()+usage.Stime.Nano()) / 1e9
		fmt.Fprintf(w, "nexus_process_cpu_seconds_total %f\n", seconds)
	}
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	fmt.Fprintf(w, "nexus_heap_bytes %d\nnexus_goroutines %d\n", memory.HeapAlloc, runtime.NumGoroutine())
}
