package main

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// Scores only stored, synthetic measurements. The browser cannot supply
// a URL, a model identifier, or arbitrary inputs to the inference service.
func (s site) scores(w http.ResponseWriter, r *http.Request) {
	rows, e := s.edge.Query("SELECT data FROM events WHERE seq>(SELECT max(seq)-61 FROM events) ORDER BY seq")
	check(e)
	defer rows.Close()
	data := map[string][][3]float64{}
	var ts string
	for rows.Next() {
		var raw string
		check(rows.Scan(&raw))
		var m sample
		check(json.Unmarshal([]byte(raw), &m))
		if !m.valid() {
			continue
		}
		data[m.MachineId] = append(data[m.MachineId], [3]float64{*m.Temperature, *m.Vibration, *m.PowerKw})
		ts = m.Timestamp.Format("2006-01-02T15:04:05Z")
	}
	check(rows.Err())
	if len(data) != len(fleet) || len(data[fleet[0]]) < 11 {
		http.Error(w, "warming up", 503)
		return
	}
	body, e := json.Marshal(data)
	check(e)
	req, e := http.NewRequestWithContext(r.Context(), "POST", "http://anomaly:8000/fleet", bytes.NewReader(body))
	check(e)
	req.Header.Set("Content-Type", "application/json")
	res, e := client.Do(req)
	if e != nil {
		http.Error(w, "ML profile disabled or unavailable", 503)
		return
	}
	defer res.Body.Close()
	var values map[string]struct {
		Score float64 `json:"score"`
	}
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&values) != nil {
		http.Error(w, "inference unavailable", 502)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"values": values, "timestamp": ts})
}
