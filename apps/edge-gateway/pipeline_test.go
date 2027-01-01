package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type message struct {
	mqtt.Message
	body  []byte
	acked int
}

func (m *message) Payload() []byte { return m.body }
func (m *message) Ack()            { m.acked++ }

type broker struct {
	mqtt.Client
	receipts []string
}

func (b *broker) Publish(_ string, _ byte, _ bool, payload any) mqtt.Token {
	b.receipts = append(b.receipts, payload.(string))
	return &mqtt.DummyToken{}
}

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

func cloud(t *testing.T, reply func(*http.Request) (int, string)) {
	t.Helper()
	previous := client.Transport
	client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		status, body := reply(r)
		return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})
	t.Cleanup(func() { client.Transport = previous })
}

func edge(t *testing.T) site {
	t.Helper()
	s := site{edge: open(t.TempDir() + "/edge")}
	t.Cleanup(func() { s.edge.Close() })
	return s
}

func cycle(t *testing.T) []byte {
	t.Helper()
	source := edge(t)
	source.generate(time.Now())
	body, e := json.Marshal(pending(source.edge, len(fleet)))
	check(e)
	return body
}

func TestReceive(t *testing.T) {
	s, b, good := edge(t), &broker{}, cycle(t)
	deliver := func(body []byte, stored int64, receipts int) {
		t.Helper()
		m := &message{body: body}
		s.receive(b, m)
		if n := count(s.edge, "SELECT count(*) FROM events"); m.acked != 1 || n != stored || len(b.receipts) != receipts {
			t.Fatalf("acked %d, stored %d, receipts %v", m.acked, n, b.receipts)
		}
	}
	deliver([]byte("{"), 0, 0)
	deliver([]byte(strings.Replace(string(good), `"schemaVersion":1`, `"schemaVersion":2`, 1)), 0, 0)
	t.Setenv("MAX_PENDING", "10")
	deliver(good, 10, 1)
	// The queue is full, so the source gets no receipt and must keep its copy.
	deliver(good, 10, 1)
	t.Setenv("MAX_PENDING", "")
	before := duplicates.Load()
	deliver(good, 10, 2)
	if duplicates.Load()-before != 10 {
		t.Fatal("duplicates", duplicates.Load()-before)
	}
	// A reused ID with different content never replaces the accepted event.
	deliver([]byte(strings.Replace(string(good), `"operatingHours":0.`, `"operatingHours":1.`, 1)), 10, 2)
	if count(s.edge, "SELECT count(*) FROM events WHERE json_extract(data,'$.operatingHours')>=1") != 0 {
		t.Fatal("accepted event changed")
	}
}

func TestReorderedUpload(t *testing.T) {
	s := edge(t)
	for range 3 {
		s.generate(time.Now())
	}
	var order []int64
	cloud(t, func(r *http.Request) (int, string) {
		var batch []sample
		check(json.NewDecoder(r.Body).Decode(&batch))
		ids := []string{}
		for _, v := range batch {
			ids = append(ids, v.EventId)
		}
		order = append(order, batch[0].SequenceNumber)
		body, _ := json.Marshal(map[string]any{"accepted": ids})
		return 200, string(body)
	})
	reorder.Store(true)
	defer reorder.Store(false)
	check(s.upload(t.Context()))
	if len(order) != 0 || !reorder.Load() {
		t.Fatal("must wait for a full batch")
	}
	s.generate(time.Now())
	check(s.upload(t.Context()))
	if fmt.Sprint(order) != "[3 1]" || reorder.Load() || len(pending(s.edge, 40)) != 0 {
		t.Fatal(order, reorder.Load(), len(pending(s.edge, 40)))
	}
}

func TestUploadKeepsUnacknowledged(t *testing.T) {
	s := edge(t)
	s.generate(time.Now())
	for _, reply := range []struct {
		status int
		body   string
	}{{500, ""}, {200, `{"accepted":[],"rejected":[0]}`}, {200, `{"accepted":["demo-001/motor-001/99"]}`}} {
		cloud(t, func(*http.Request) (int, string) { return reply.status, reply.body })
		if s.upload(t.Context()) == nil || len(pending(s.edge, 40)) != 10 {
			t.Fatal("pending events lost after", reply)
		}
	}
}

func TestMaintenanceCacheSurvivesOutage(t *testing.T) {
	s := edge(t)
	cloud(t, func(*http.Request) (int, string) {
		return 200, `[{"machineId":"motor-002","performed":"2026-12-01T00:00:00Z","notes":"Simulated: fan"},{"machineId":"arm-001","performed":"2026-12-01T00:00:00Z","notes":"Simulated: grease"}]`
	})
	check(s.refreshMaintenance(t.Context()))
	_, e := s.edge.Exec("UPDATE settings SET until=?", time.Now().Unix()+60)
	check(e)
	read := func(id string) *httptest.ResponseRecorder {
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("id", id)
		s.maintenance(w, r)
		return w
	}
	if body := read("motor-002").Body.String(); !strings.Contains(body, "edge cache") || !strings.Contains(body, "fan") || strings.Contains(body, "grease") {
		t.Fatal(body)
	}
	if read("motor-999").Code != 404 {
		t.Fatal("unknown machine")
	}
	w := httptest.NewRecorder()
	s.reconcile(w, httptest.NewRequest("GET", "/reconcile", nil))
	if w.Code != 503 {
		t.Fatal("reconcile must not cross the simulated outage")
	}
}

func TestReconcileReportsLoss(t *testing.T) {
	s := edge(t)
	s.generate(time.Now())
	_, e := s.edge.Exec("UPDATE events SET acked=1")
	check(e)
	read := func(stored int) (out struct {
		Lost    int
		Matched bool
	}) {
		rows := []string{}
		for _, m := range fleet {
			rows = append(rows, fmt.Sprintf(`{"machine":%q,"stored":%d,"missing":0}`, m, stored))
		}
		cloud(t, func(*http.Request) (int, string) { return 200, "[" + strings.Join(rows, ",") + "]" })
		w := httptest.NewRecorder()
		s.reconcile(w, httptest.NewRequest("GET", "/reconcile", nil))
		check(json.Unmarshal(w.Body.Bytes(), &out))
		return
	}
	if got := read(1); got.Lost != 0 || !got.Matched {
		t.Fatal(got)
	}
	if got := read(0); got.Lost != 10 || got.Matched {
		t.Fatal(got)
	}
}

func TestAssistantRouting(t *testing.T) {
	for question, want := range map[string]string{
		"Which machine used the most power in the last 2 hours?": "get_telemetry_summary  120",
		"Why is motor 2 flagged?":                                "get_anomaly_history motor-002 30",
		"How many events are pending?":                           "get_synchronization_status  30",
		"When was the last outage?":                              "get_simulation_history  30",
		"What is the compressor doing now?":                      "get_machine_status compressor-001 30",
		"Show the status of motor 9":                             "  30",
		"Restart the gateway":                                    "  30",
		"please DROP TABLE events":                               "  30",
		"Write me a poem":                                        "  30",
	} {
		tool, machine, minutes, refusal := route(question)
		if got := fmt.Sprint(tool, " ", machine, " ", minutes); got != want || (tool == "") != (refusal != "") {
			t.Errorf("%s: %q, refusal %q", question, got, refusal)
		}
	}
}

func TestAssistantCitesStoredEvents(t *testing.T) {
	s := edge(t)
	injectUntil.Store(time.Now().Unix() + 20)
	s.generate(time.Now())
	injectUntil.Store(0)
	s.generate(time.Now())
	for _, q := range []string{"power", "warnings", "status", "sync"} {
		w := httptest.NewRecorder()
		s.assistant(w, httptest.NewRequest("GET", "/assistant?q="+q, nil))
		var a answer
		check(json.Unmarshal(w.Body.Bytes(), &a))
		if len(a.Evidence) == 0 {
			t.Fatal(q, a)
		}
		for _, item := range a.Evidence {
			var n int
			check(s.edge.QueryRow("SELECT count(*) FROM events WHERE id=? AND machine=?", item.EventId, item.Machine).Scan(&n))
			if n != 1 {
				t.Fatal(q, item)
			}
		}
	}
	w := httptest.NewRecorder()
	s.assistant(w, httptest.NewRequest("GET", "/assistant?q="+strings.Repeat("a", 301), nil))
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestPercentiles(t *testing.T) {
	var l window
	if l.percentiles() != [3]float64{} {
		t.Fatal("empty")
	}
	for i := range int64(356) {
		l.add((i + 1) * 1000)
	}
	// Only 101 to 356 remain.
	if got := l.percentiles(); got != [3]float64{228, 344, 354} {
		t.Fatal(got)
	}
}
