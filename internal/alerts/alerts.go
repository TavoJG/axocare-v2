// Package alerts evaluates fresh local evidence and persists delivery intents.
package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/status"
	"github.com/TavoJG/axocare-v2/internal/store"
)

type Timer struct {
	Since, Recovery, Last int64
	Incident              string
}
type State struct {
	Boot     string
	Sequence int64
	Rules    map[string]*Timer
	Lost     int64
}
type Engine struct{ Store *store.Store }
type PublicIncident struct {
	ID       string  `json:"id"`
	Rule     string  `json:"rule"`
	State    string  `json:"state"`
	Priority string  `json:"priority"`
	Opened   string  `json:"opened_at"`
	Resolved *string `json:"resolved_at"`
}

func rule(s *State, name string) *Timer {
	if s.Rules == nil {
		s.Rules = map[string]*Timer{}
	}
	if s.Rules[name] == nil {
		s.Rules[name] = &Timer{Since: -1, Recovery: -1, Last: -1}
	}
	return s.Rules[name]
}
func load(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (State, error) {
	var raw []byte
	s := State{Rules: map[string]*Timer{}}
	err := q.QueryRowContext(ctx, `SELECT payload FROM alert_state WHERE id=1`).Scan(&raw)
	if err == sql.ErrNoRows {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(raw, &s)
	return s, err
}
func (e *Engine) Tick(ctx context.Context, now time.Time, snap status.Snapshot) error {
	state, err := load(ctx, e.Store.Database())
	if err != nil {
		return err
	}
	seq := state.Sequence
	if state.Boot != snap.Boot {
		seq = 0
	}
	samples, err := e.Store.SamplesAfter(ctx, snap.Boot, seq)
	if err != nil {
		return err
	}
	return e.Evaluate(ctx, now, snap, samples)
}
func transition(ctx context.Context, tx *sql.Tx, t *Timer, name string, fire, recover bool, priority int, now time.Time) error {
	if t.Incident == "" && fire {
		id := model.ID()
		level := "normal"
		if priority == 1 {
			level = "high"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO incidents(id,rule,state,priority,opened_at,updated) VALUES(?,?,'firing',?,?,?)`, id, name, level, now.UTC().Format(time.RFC3339Nano), now.UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notifications(id,incident,kind,message,priority,next_attempt) VALUES(?,?,'opening',?,?,?)`, model.ID(), id, name+" is firing. Check current measurements and their age.", priority, now.UnixMilli()); err != nil {
			return err
		}
		t.Incident = id
		t.Since = -1
		t.Recovery = -1
	} else if t.Incident != "" && recover {
		if _, err := tx.ExecContext(ctx, `UPDATE incidents SET state='resolved',resolved_at=?,updated=? WHERE id=?`, now.UTC().Format(time.RFC3339Nano), now.UnixMilli(), t.Incident); err != nil {
			return err
		}
		// Replace an undelivered opening with an explicitly historical summary.
		if _, err := tx.ExecContext(ctx, `UPDATE notifications SET message=?,priority=0 WHERE incident=? AND kind='opening' AND accepted IS NULL`, name+" episode ended before confirmed notification delivery; this is historical, not currently firing.", t.Incident); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM notifications WHERE incident=? AND kind='reminder' AND accepted IS NULL`, t.Incident); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notifications(id,incident,kind,message,priority,next_attempt) SELECT ?,id,'recovery',?,0,? FROM incidents WHERE id=? AND notified=1`, model.ID(), name+" recovered with fresh evidence.", now.UnixMilli(), t.Incident); err != nil {
			return err
		}
		t.Incident = ""
		t.Since = -1
		t.Recovery = -1
	}
	return nil
}
func temperature(ctx context.Context, tx *sql.Tx, state *State, name string, value float64, valid bool, up int64, now time.Time) error {
	t := rule(state, name)
	if !valid || t.Last < 0 || up <= t.Last || up-t.Last > 20000 {
		t.Since = -1
		t.Recovery = -1
	}
	t.Last = up
	if !valid {
		return nil
	}
	trigger, recovery, duration, priority := value > 20.5, value <= 20, int64(60000), 1
	if name == "temperature_low" {
		trigger = value < 14
		recovery = value >= 14.5
		duration = 300000
		priority = 0
	}
	if t.Incident == "" {
		if !trigger {
			t.Since = -1
			return nil
		}
		if t.Since < 0 {
			t.Since = up
		}
		return transition(ctx, tx, t, name, up-t.Since >= duration, false, priority, now)
	}
	if !recovery {
		t.Recovery = -1
		return nil
	}
	if t.Recovery < 0 {
		t.Recovery = up
	}
	return transition(ctx, tx, t, name, false, up-t.Recovery >= 60000, priority, now)
}
func (e *Engine) Evaluate(ctx context.Context, now time.Time, snap status.Snapshot, samples []model.Sample) error {
	tx, err := e.Store.Database().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := load(ctx, tx)
	if err != nil {
		return err
	}
	if state.Boot != snap.Boot {
		state.Boot = snap.Boot
		state.Sequence = 0
		for _, t := range state.Rules {
			t.Since = -1
			t.Recovery = -1
			t.Last = -1
		}
	}
	for _, v := range samples {
		if v.Boot != snap.Boot || v.Sequence <= state.Sequence {
			continue
		}
		if v.Uptime > snap.Uptime {
			break
		}
		state.Sequence = v.Sequence
		if v.Kind != "sensor" {
			continue
		}
		m := v.Metrics["water_temperature_c"]
		valid := m.Valid() && v.Observed != nil && snap.Health.Clock && v.Uptime <= snap.Uptime && snap.Uptime-v.Uptime <= 20000
		value := 0.0
		if m.Valid() {
			value = *m.Value
		}
		for _, name := range []string{"temperature_high", "temperature_low"} {
			if err = temperature(ctx, tx, &state, name, value, valid, v.Uptime, now); err != nil {
				return err
			}
		}
	}
	// No new observation can prove continuity after a gap.
	for _, name := range []string{"temperature_high", "temperature_low"} {
		t := rule(&state, name)
		if !snap.Health.Clock || t.Last < 0 || snap.Uptime-t.Last > 20000 {
			t.Since = -1
			t.Recovery = -1
		}
	}
	missing := func(age *float64, threshold float64) bool {
		if age == nil {
			return float64(snap.Uptime)/1000 >= threshold
		}
		return *age >= threshold
	}
	conditions := []struct {
		name  string
		bad   bool
		delay int64
	}{
		{"water_unavailable", missing(snap.Health.WaterAge, 60), 0},
		{"shelly_unavailable", missing(snap.Health.PowerAge, 60), 0},
		{"ambient_unavailable", missing(snap.Health.AmbientAge, 300), 0},
		{"storage_failure", !snap.Health.Storage, 0},
		{"storage_pressure", snap.Pressure || snap.Health.Lost > state.Lost, 0},
		{"clock_unavailable", !snap.Health.Clock, 60000},
	}
	for _, v := range conditions {
		t := rule(&state, v.name)
		if v.name == "shelly_unavailable" && snap.PowerDisabled {
			t.Since = -1
			t.Recovery = -1
			continue
		}
		if v.bad {
			t.Recovery = -1
			if t.Since < 0 {
				t.Since = snap.Uptime
			}
			err = transition(ctx, tx, t, v.name, snap.Uptime-t.Since >= v.delay, false, 0, now)
		} else {
			t.Since = -1
			fresh := func(age *float64, limit float64) bool { return age != nil && *age <= limit }
			if v.name == "water_unavailable" && !fresh(snap.Health.WaterAge, 20) || v.name == "shelly_unavailable" && !fresh(snap.Health.PowerAge, 15) || v.name == "ambient_unavailable" && !fresh(snap.Health.AmbientAge, 20) {
				continue
			}
			recover := true
			if v.name == "storage_pressure" {
				if t.Recovery < 0 {
					t.Recovery = snap.Uptime
				}
				recover = snap.Uptime-t.Recovery >= 60000
			}
			err = transition(ctx, tx, t, v.name, false, recover, 0, now)
		}
		if err != nil {
			return err
		}
	}
	state.Lost = snap.Health.Lost
	// One coalesced reminder per active incident, scheduled from provider acceptance.
	if _, err = tx.ExecContext(ctx, `INSERT INTO notifications(id,incident,kind,message,priority,next_attempt)
 SELECT lower(hex(randomblob(16))),id,'reminder',rule||' remains firing; check fresh data and its age.',CASE priority WHEN 'high' THEN 1 ELSE 0 END,?
 FROM incidents WHERE state='firing' AND notified=1 AND last_accepted<=? AND (rule!='shelly_unavailable' OR ?=0)
 ON CONFLICT(incident,kind) DO UPDATE SET accepted=NULL,next_attempt=excluded.next_attempt,message=excluded.message
 WHERE notifications.accepted IS NOT NULL`, now.UnixMilli(), now.Add(-20*time.Minute).UnixMilli(), snap.PowerDisabled); err != nil {
		return err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO alert_state VALUES(1,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload`, raw); err != nil {
		return err
	}
	// Keep durable history bounded. Pending deliveries remain until resolved/sent.
	if _, err = tx.ExecContext(ctx, `DELETE FROM notifications WHERE accepted IS NOT NULL AND accepted<?`, now.Add(-30*24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM incidents WHERE state='resolved' AND updated<? AND NOT EXISTS(SELECT 1 FROM notifications WHERE incident=incidents.id)`, now.Add(-365*24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}
func (e *Engine) Incidents(ctx context.Context, limit int) ([]PublicIncident, error) {
	if limit < 1 || limit > 100 {
		return nil, errors.New("invalid limit")
	}
	rows, err := e.Store.Database().QueryContext(ctx, `SELECT id,rule,state,priority,opened_at,resolved_at FROM incidents ORDER BY updated DESC,id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PublicIncident{}
	for rows.Next() {
		var v PublicIncident
		var resolved sql.NullString
		if err = rows.Scan(&v.ID, &v.Rule, &v.State, &v.Priority, &v.Opened, &resolved); err != nil {
			return nil, err
		}
		if resolved.Valid {
			v.Resolved = &resolved.String
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type Credentials struct {
	Token string `json:"token"`
	User  string `json:"user"`
}

func ReadCredentials(path string) (Credentials, error) {
	var c Credentials
	f, err := os.Open(path)
	if err != nil {
		return c, errors.New("cannot read Pushover credentials")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4096 {
		return c, errors.New("Pushover credentials must be a private regular file")
	}
	decoder := json.NewDecoder(io.LimitReader(f, 4097))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&c); err != nil || len(c.Token) != 30 || len(c.User) != 30 {
		return Credentials{}, errors.New("invalid Pushover credentials")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return Credentials{}, errors.New("invalid Pushover credentials")
	}
	return c, nil
}

type Sender struct {
	Engine      *Engine
	Credentials Credentials
	Client      *http.Client
	Endpoint    string
}

func readableRule(name string) string {
	labels := map[string]string{"temperature_high": "High water temperature", "temperature_low": "Low water temperature", "water_unavailable": "Water sensor unavailable", "shelly_unavailable": "Chiller telemetry unavailable", "ambient_unavailable": "Ambient sensor unavailable", "storage_failure": "Storage write failure", "storage_pressure": "Storage pressure or data loss", "clock_unavailable": "Clock synchronization unavailable"}
	if label, ok := labels[name]; ok {
		return label
	}
	return name
}

func (s *Sender) Deliver(ctx context.Context, now time.Time, snap status.Snapshot) error {
	db := s.Engine.Store.Database()
	var maintenance string
	err := db.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key='maintenance_until'`).Scan(&maintenance)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if end, _ := time.Parse(time.RFC3339Nano, maintenance); end.After(now) {
		return nil
	}
	var id, incident, kind, message, state, ruleName string
	var priority, attempts int
	err = db.QueryRowContext(ctx, `SELECT n.id,n.incident,n.kind,n.message,n.priority,n.attempts,i.state,i.rule FROM notifications n JOIN incidents i ON i.id=n.incident WHERE accepted IS NULL AND next_attempt<=? AND (i.rule!='shelly_unavailable' OR ?=0) ORDER BY n.priority DESC,n.next_attempt,n.id LIMIT 1`, now.UnixMilli(), snap.PowerDisabled).Scan(&id, &incident, &kind, &message, &priority, &attempts, &state, &ruleName)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	message = strings.ReplaceAll(message, ruleName, readableRule(ruleName))
	if kind == "reminder" && state != "firing" {
		_, err = db.ExecContext(ctx, `DELETE FROM notifications WHERE id=?`, id)
		return err
	}
	if state == "resolved" && kind == "opening" {
		message = "Historical episode ended before confirmed notification delivery. " + message
		priority = 0
	}
	// Every retry rechecks freshness; retained incident state is never a new reading.
	age := "unavailable"
	if snap.Health.WaterAge != nil {
		age = fmt.Sprintf("%.0f seconds", *snap.Health.WaterAge)
	}
	lastValue := "unavailable"
	readCtx, stopRead := context.WithTimeout(ctx, time.Second)
	reading, readErr := s.Engine.Store.Latest(readCtx, "water_temperature_c", true)
	stopRead()
	if readErr == nil && reading.Metric.Valid() {
		lastValue = fmt.Sprintf("%.2f C", *reading.Metric.Value)
	}
	message += " Last valid water temperature: " + lastValue + ". Water observation age: " + age + ". Retained incident values may be stale."
	endpoint := s.Endpoint
	if endpoint == "" {
		endpoint = "https://api.pushover.net/1/messages.json"
	}
	form := url.Values{"token": {s.Credentials.Token}, "user": {s.Credentials.User}, "title": {"Axocare"}, "message": {message}, "priority": {fmt.Sprint(priority)}}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("cannot create notification request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	response, sendErr := client.Do(req)
	accepted := false
	retry := 30 * time.Second * time.Duration(1<<min(attempts, 4))
	if retry > 5*time.Minute {
		retry = 5 * time.Minute
	}
	if sendErr == nil {
		var result struct {
			Status int `json:"status"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&result)
		response.Body.Close()
		accepted = response.StatusCode == 200 && decodeErr == nil && result.Status == 1
		if seconds, parseErr := time.ParseDuration(response.Header.Get("Retry-After") + "s"); parseErr == nil && seconds > retry {
			retry = min(seconds, time.Hour)
		}
	}
	if !accepted {
		_, err = db.ExecContext(ctx, `UPDATE notifications SET attempts=attempts+1,next_attempt=? WHERE id=? AND accepted IS NULL`, now.Add(retry).UnixMilli(), id)
		if err != nil {
			return err
		}
		return errors.New("notification delivery unconfirmed; retry scheduled")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE notifications SET accepted=? WHERE id=?`, now.UnixMilli(), id); err != nil {
		return err
	}
	// A historical summary does not imply that an active opening was delivered.
	if _, err = tx.ExecContext(ctx, `UPDATE incidents SET notified=CASE WHEN state='firing' THEN 1 ELSE notified END,last_accepted=? WHERE id=?`, now.UnixMilli(), incident); err != nil {
		return err
	}
	return tx.Commit()
}
