package main

import (
	"fmt"
	"testing"
	"time"
)

func TestRecovery(t *testing.T) {
	dir := t.TempDir()
	s := site{open(dir + "/edge"), open(dir + "/cloud")}
	defer s.cloud.Close()
	checkExec := func(q string) {
		t.Helper()
		if _, e := s.edge.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	checkExec(fmt.Sprintf("UPDATE settings SET until=%d", time.Now().Unix()+60))
	for i := 0; i < 6; i++ {
		s.generate(time.Unix(int64(i), 0))
		check(s.syncBatch())
	}
	s.edge.Close()
	s.edge = open(dir + "/edge")
	defer s.edge.Close()
	if !s.offline() || count(s.edge, "SELECT count(*) FROM events WHERE acked=0") != 60 || count(s.cloud, "SELECT count(*) FROM events") != 0 {
		t.Fatal("outage or restart")
	}
	checkExec("UPDATE settings SET until=0")
	check(s.syncBatch())
	if count(s.edge, "SELECT count(*) FROM events WHERE acked=0") != 20 {
		t.Fatal("batch limit")
	}
	checkExec("UPDATE events SET acked=0")
	s.generate(time.Now())
	check(s.syncBatch())
	check(s.syncBatch())
	if count(s.edge, "SELECT count(*) FROM events WHERE acked=0") != 0 || count(s.cloud, "SELECT count(*) FROM events") != 70 {
		t.Fatal("replay")
	}
	for _, m := range fleet {
		for i := 1; i <= 7; i++ {
			var id string
			want := fmt.Sprintf("demo-001/%s/%d", m, i)
			if err := s.cloud.QueryRow("SELECT id FROM events WHERE id=?", want).Scan(&id); err != nil {
				t.Fatal(want, err)
			}
		}
	}
}
