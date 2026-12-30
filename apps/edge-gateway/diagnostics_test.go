package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestThirtyMinuteSummary(t *testing.T) {
	s := site{edge: open(":memory:")}
	defer s.edge.Close()
	now := time.Now()
	s.generate(now.Add(-31 * time.Minute))
	s.generate(now.Add(-time.Minute))
	s.generate(now.Add(time.Hour))
	recorder := httptest.NewRecorder()
	s.summary(recorder, httptest.NewRequest("GET", "/summary", nil))
	var rows []struct {
		Samples     int
		First, Last string
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 10 {
		t.Fatalf("expected ten machines, got %d", len(rows))
	}
	for _, row := range rows {
		if row.Samples != 1 || row.First != row.Last || row.First != now.Add(-time.Minute).UTC().Format(time.RFC3339Nano) {
			t.Fatalf("unexpected observation window: %+v", row)
		}
	}
}
