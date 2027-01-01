package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The assistant is a deterministic router over five fixed read-only tools. Question
// text selects a tool and two bounded arguments. It never reaches SQL or a control.
type evidence struct {
	EventId   string `json:"eventId"`
	Machine   string `json:"machine"`
	Timestamp string `json:"timestamp"`
	Detail    string `json:"detail"`
}
type answer struct {
	Question  string         `json:"question"`
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
	Answer    string         `json:"answer"`
	From      string         `json:"from"`
	To        string         `json:"to"`
	Page      string         `json:"page"`
	Evidence  []evidence     `json:"evidence"`
}

var (
	command   = regexp.MustCompile(`^(please |can you |could you )*(restart|stop|start|shut|turn|set|run|execute|inject|disable|enable|delete|drop|update|insert|pause|restore|disconnect|replay|select)\b`)
	unit      = regexp.MustCompile(`\b(conveyor|arm|motor|compressor|packaging|cooling)s?(?:[\s-]+(?:unit|line|belt))?[\s#-]*(\d{1,3})?\b`)
	duration  = regexp.MustCompile(`\b(\d{1,4})\s*(minute|min|hour|hr|h)s?\b`)
	aboutSync = regexp.MustCompile(`\b(sync\w*|pending|queue\w*|backlog|upload\w*|lost|loss|missing|cloud|duplicate\w*)\b`)
	aboutRuns = regexp.MustCompile(`\b(outages?|disconnect\w*|offline|simulations?|scenarios?|experiments?)\b`)
	aboutBad  = regexp.MustCompile(`\b(anomal\w*|warnings?|alerts?|flagged|faults?|spikes?|unusual|abnormal|why)\b`)
	aboutNow  = regexp.MustCompile(`\b(now|current\w*|status|state|running|doing)\b`)
	aboutLoad = regexp.MustCompile(`\b(power|kw|energy|consum\w*|average|mean|highest|hottest|maximum|max|peak|temperature|summar\w*|telemetry)\b`)
)

const supported = "I can answer about machine status, power and temperature summaries, warnings, synchronization and simulated outages. Try \"Which machine used the most power in the last 30 minutes?\""

// route maps a question to a tool. An empty tool means the question is refused.
func route(question string) (tool, machine string, minutes int, refusal string) {
	q := strings.ToLower(strings.TrimSpace(question))
	minutes = 30
	if command.MatchString(q) {
		return "", "", minutes, "This assistant is read-only. It cannot run commands, change the simulation or execute SQL. Use the Resilience lab for simulated faults."
	}
	if m := duration.FindStringSubmatch(q); m != nil {
		minutes, _ = strconv.Atoi(m[1])
		if m[2][0] == 'h' {
			minutes *= 60
		}
		minutes = min(max(minutes, 1), 1440)
	} else if strings.Contains(q, "last hour") || strings.Contains(q, "past hour") {
		minutes = 60
	}
	if m := unit.FindStringSubmatch(q); m != nil {
		n, _ := strconv.Atoi(m[2])
		only := m[1] == "compressor" || m[1] == "packaging" || m[1] == "cooling"
		if m[2] == "" && only {
			n = 1
		}
		if m[2] != "" || only {
			machine = fmt.Sprintf("%s-%03d", m[1], n)
			if !slices.Contains(fleet, machine) {
				return "", "", minutes, "There is no simulated machine named " + machine + "."
			}
		}
	}
	switch {
	case aboutSync.MatchString(q):
		return "get_synchronization_status", "", minutes, ""
	case aboutRuns.MatchString(q):
		return "get_simulation_history", "", minutes, ""
	case aboutBad.MatchString(q):
		return "get_anomaly_history", machine, minutes, ""
	case aboutNow.MatchString(q):
		return "get_machine_status", machine, minutes, ""
	case aboutLoad.MatchString(q):
		return "get_telemetry_summary", machine, minutes, ""
	case machine != "":
		return "get_machine_status", machine, minutes, ""
	}
	return "", "", minutes, supported
}

func (s site) assistant(w http.ResponseWriter, r *http.Request) {
	question := r.URL.Query().Get("q")
	if question == "" || len(question) > 300 {
		http.Error(w, "Ask a question of up to 300 characters", 400)
		return
	}
	tool, machine, minutes, refusal := route(question)
	a := answer{Question: question, Tool: tool, Arguments: map[string]any{}, Answer: refusal, Page: "overview", Evidence: []evidence{}}
	if machine != "" {
		a.Arguments["machine"] = machine
	}
	switch tool {
	case "get_machine_status":
		s.machineStatus(&a, machine)
	case "get_telemetry_summary":
		a.Arguments["minutes"] = minutes
		s.telemetrySummary(&a, machine, minutes, strings.ToLower(question))
	case "get_anomaly_history":
		a.Arguments["minutes"] = minutes
		s.anomalyHistory(&a, machine, minutes)
	case "get_synchronization_status":
		s.syncStatus(&a)
	case "get_simulation_history":
		s.simulationHistory(&a)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(a)
}

// window reads validated samples from the last minutes, oldest first. The simulator
// emits at most one cycle per second, so the sequence bound keeps the scan indexed.
func (s site) window(machine string, minutes int, faults bool) []sample {
	since := time.Now().UTC().Add(-time.Duration(minutes) * time.Minute)
	rows, e := s.edge.Query(`SELECT data FROM events
 WHERE seq>(SELECT coalesce(max(seq),0) FROM events)-? AND (?='' OR machine=?)
 AND (NOT ? OR json_extract(data,'$.fault')=1)
 AND julianday(json_extract(data,'$.timestamp')) BETWEEN julianday(?) AND julianday('now','+1 minute')
 ORDER BY seq,machine`, minutes*60+60, machine, machine, faults, since.Format(time.RFC3339Nano))
	check(e)
	defer rows.Close()
	out := []sample{}
	for rows.Next() {
		var raw string
		check(rows.Scan(&raw))
		var v sample
		check(json.Unmarshal([]byte(raw), &v))
		if v.valid() {
			out = append(out, v)
		}
	}
	check(rows.Err())
	return out
}
func cite(v sample) evidence {
	return evidence{v.EventId, v.MachineId, v.Timestamp.Format(time.RFC3339), fmt.Sprintf("%.1f °C, %.2f mm/s, %.1f kW, %s", *v.Temperature, *v.Vibration, *v.PowerKw, v.Status)}
}
func (a *answer) span(rows []sample) {
	if len(rows) > 0 {
		a.From, a.To = rows[0].Timestamp.Format(time.RFC3339), rows[len(rows)-1].Timestamp.Format(time.RFC3339)
	}
}
func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

func (s site) machineStatus(a *answer, machine string) {
	a.Page = "explorer"
	rows, e := s.edge.Query("SELECT data FROM events WHERE seq=(SELECT max(seq) FROM events) AND (?='' OR machine=?) ORDER BY machine", machine, machine)
	check(e)
	defer rows.Close()
	latest, warnings := []sample{}, []string{}
	for rows.Next() {
		var raw string
		check(rows.Scan(&raw))
		var v sample
		check(json.Unmarshal([]byte(raw), &v))
		if !v.valid() {
			continue
		}
		latest = append(latest, v)
		if v.Fault {
			warnings = append(warnings, v.MachineId)
		}
		if v.Fault || machine != "" {
			a.Evidence = append(a.Evidence, cite(v))
		}
	}
	check(rows.Err())
	a.span(latest)
	switch {
	case len(latest) == 0:
		a.Answer = "No telemetry is stored at the edge yet."
	case machine != "":
		v := latest[0]
		a.Answer = fmt.Sprintf("%s is %s at %.1f °C, %.2f mm/s and %.1f kW in its latest stored reading.", machine, v.Status, *v.Temperature, *v.Vibration, *v.PowerKw)
	case len(warnings) == 0:
		a.Answer = fmt.Sprintf("All %d machines are running in the latest stored cycle.", len(latest))
		a.Evidence = append(a.Evidence, cite(latest[0]))
	default:
		a.Answer = fmt.Sprintf("%s of %d in warning state: %s.", plural(len(warnings), "machine"), len(latest), strings.Join(warnings, ", "))
	}
}

func (s site) telemetrySummary(a *answer, machine string, minutes int, q string) {
	a.Page = "intelligence"
	rows := s.window(machine, minutes, false)
	a.span(rows)
	if len(rows) == 0 {
		a.Answer = fmt.Sprintf("No telemetry is stored for the last %s.", plural(minutes, "minute"))
		return
	}
	power, samples := map[string]float64{}, map[string]int{}
	hottest, strongest := rows[0], map[string]sample{}
	for _, v := range rows {
		power[v.MachineId] += *v.PowerKw
		samples[v.MachineId]++
		if *v.Temperature > *hottest.Temperature {
			hottest = v
		}
		if top, ok := strongest[v.MachineId]; !ok || *v.PowerKw > *top.PowerKw {
			strongest[v.MachineId] = v
		}
	}
	if strings.Contains(q, "temperature") || strings.Contains(q, "hot") {
		a.Answer = fmt.Sprintf("The highest temperature was %.1f °C on %s across %s.", *hottest.Temperature, hottest.MachineId, plural(len(rows), "stored reading"))
		a.Evidence = append(a.Evidence, cite(hottest))
		return
	}
	mean := func(id string) float64 { return power[id] / float64(samples[id]) }
	leader := rows[0].MachineId
	for _, id := range fleet {
		if samples[id] > 0 && mean(id) > mean(leader) {
			leader = id
		}
	}
	a.Evidence = append(a.Evidence, cite(strongest[leader]), cite(hottest))
	if machine != "" {
		a.Answer = fmt.Sprintf("%s averaged %.2f kW and peaked at %.1f °C across %s.", machine, mean(machine), *hottest.Temperature, plural(len(rows), "stored reading"))
		return
	}
	a.Answer = fmt.Sprintf("%s drew the most power at %.2f kW on average. The highest temperature was %.1f °C on %s. This covers %s.", leader, mean(leader), *hottest.Temperature, hottest.MachineId, plural(len(rows), "stored reading"))
}

func (s site) anomalyHistory(a *answer, machine string, minutes int) {
	a.Page = "intelligence"
	rows := s.window(machine, minutes, true)
	a.span(rows)
	subject := "Across the fleet"
	if machine != "" {
		subject = "For " + machine
	}
	if len(rows) == 0 {
		a.Answer = fmt.Sprintf("%s, no warnings are stored for the last %s.", subject, plural(minutes, "minute"))
		return
	}
	// Consecutive cycles on one machine belong to one episode.
	last, episodes, peak := map[string]int64{}, 0, rows[0]
	for _, v := range rows {
		if n, ok := last[v.MachineId]; !ok || v.SequenceNumber > n+1 {
			episodes++
		}
		last[v.MachineId] = v.SequenceNumber
		if *v.Temperature > *peak.Temperature {
			peak = v
		}
	}
	a.Answer = fmt.Sprintf("%s, %s in %s. The simulator raises a warning above 80 °C. The peak was %.1f °C on %s.", subject, plural(len(rows), "warning reading"), plural(episodes, "episode"), *peak.Temperature, peak.MachineId)
	a.Evidence = append(a.Evidence, cite(peak))
	for i := len(rows) - 1; i >= 0 && len(a.Evidence) < 5; i-- {
		if rows[i].EventId != peak.EventId {
			a.Evidence = append(a.Evidence, cite(rows[i]))
		}
	}
}

func (s site) syncStatus(a *answer) {
	a.Page = "sync"
	var accepted, waiting, gaps int64
	check(s.edge.QueryRow("SELECT count(*),coalesce(sum(1-acked),0) FROM events").Scan(&accepted, &waiting))
	check(s.edge.QueryRow("SELECT coalesce(sum(gaps),0) FROM (SELECT max(seq)-count(*) gaps FROM events GROUP BY machine)").Scan(&gaps))
	a.Answer = fmt.Sprintf("The link is %s. The edge accepted %d events, %d are acknowledged by the cloud and %d wait in the durable queue. The edge ledger has %d sequence gaps.", linkMode(count(s.edge, "SELECT until FROM settings"), waiting), accepted, accepted-waiting, waiting, gaps)
	for _, query := range []string{"SELECT data FROM events WHERE acked=0 ORDER BY seq,id LIMIT 1", "SELECT data FROM events WHERE acked=1 ORDER BY seq DESC,id LIMIT 1"} {
		var raw string
		var v sample
		if s.edge.QueryRow(query).Scan(&raw) == nil && json.Unmarshal([]byte(raw), &v) == nil && v.valid() {
			c := cite(v)
			c.Detail = "newest acknowledged event"
			if strings.Contains(query, "acked=0") {
				c.Detail = "oldest pending event"
			}
			a.Evidence = append(a.Evidence, c)
		}
	}
}

func (s site) simulationHistory(a *answer) {
	a.Page = "resilience"
	rows, e := s.edge.Query("SELECT started,ended,baseline FROM runs ORDER BY started DESC LIMIT 5")
	check(e)
	defer rows.Close()
	var seconds int64
	for rows.Next() {
		var started, ended, baseline int64
		check(rows.Scan(&started, &ended, &baseline))
		from, to := time.Unix(started, 0).UTC().Format(time.RFC3339), time.Unix(ended, 0).UTC().Format(time.RFC3339)
		if len(a.Evidence) == 0 {
			a.To, seconds = to, ended-started
		}
		a.From = from
		a.Evidence = append(a.Evidence, evidence{fmt.Sprint("run-", started), "gateway", from, fmt.Sprintf("uploads paused until %s with %d events already accepted", to, baseline)})
	}
	check(rows.Err())
	if len(a.Evidence) == 0 {
		a.Answer = "No simulated outage is recorded in this ledger."
		return
	}
	a.Answer = fmt.Sprintf("%s listed, newest first. The latest pauses uploads for %d seconds from %s.", plural(len(a.Evidence), "simulated outage"), seconds, a.Evidence[0].Timestamp)
}
