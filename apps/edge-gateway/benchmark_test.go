package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"testing"
	"testing/quick"
	"time"
)

func TestGapAccounting(t *testing.T) {
	db := open(":memory:")
	defer db.Close()
	f := func(seq []uint8) bool {
		_, e := db.Exec("DELETE FROM events")
		check(e)
		seen := map[int]bool{}
		high := 0
		for _, n := range seq {
			k := int(n) + 1
			seen[k] = true
			high = max(k, high)
			_, e = db.Exec("INSERT OR IGNORE INTO events(id,seq,machine) VALUES(?,?,'motor-001')", k, k)
			check(e)
		}
		return int(count(db, "SELECT coalesce(max(seq),0)-count(*) FROM events")) == high-len(seen)
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}
func TestValidation(t *testing.T) {
	s := site{edge: open(":memory:")}
	defer s.edge.Close()
	s.generate(time.Now())
	for _, raw := range pending(s.edge, 10) {
		var v sample
		check(json.Unmarshal(raw, &v))
		if !v.valid() {
			t.Fatal(v)
		}
		v.SchemaVersion = 2
		if v.valid() {
			t.Fatal("future schema accepted")
		}
		v.SchemaVersion = 1
		v.Rpm = nil
		if v.valid() {
			t.Fatal("missing RPM")
		}
	}
}
func BenchmarkEdge(b *testing.B) {
	old := fleet
	defer func() { fleet = old }()
	for _, size := range []int{10, 100, 1000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			fleet = make([]string, size)
			for i := range fleet {
				fleet[i] = fmt.Sprintf("fixture-%04d", i)
			}
			s := site{edge: open(b.TempDir() + "/bench.db")}
			defer s.edge.Close()
			for i := 0; i < 5; i++ {
				s.generate(time.Unix(int64(i), 0))
			}
			samples := make([]int64, b.N)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := time.Now()
				s.generate(time.Unix(int64(i+5), 0))
				samples[i] = time.Since(start).Microseconds()
			}
			b.StopTimer()
			sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
			for _, p := range []int{50, 95, 99} {
				b.ReportMetric(float64(samples[(len(samples)*p+99)/100-1]), fmt.Sprintf("p%d-us/cycle", p))
			}
			b.ReportMetric(float64(size*b.N)/b.Elapsed().Seconds(), "events/s")
		})
	}
}

func TestInjectedSpikeAcrossLoadCycle(t *testing.T) {
	s := site{edge: open(":memory:")}
	defer s.edge.Close()
	injectUntil.Store(time.Now().Unix() + 60)
	defer injectUntil.Store(0)
	for i := 0; i < 90; i++ {
		s.generate(time.Now())
	}
	if count(s.edge, "SELECT count(*) FROM events WHERE machine='motor-002' AND json_extract(data,'$.fault')=1") != 90 {
		t.Fatal("injected warning fell below threshold")
	}
}
