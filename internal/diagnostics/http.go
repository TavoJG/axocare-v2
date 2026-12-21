// Package diagnostics serves bounded read-only Pi diagnostics.
package diagnostics

import (
	"context"
	"encoding/json"
	"github.com/TavoJG/axocare-v2/internal/alerts"
	"github.com/TavoJG/axocare-v2/internal/dashboard"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/status"
	"github.com/TavoJG/axocare-v2/internal/store"
)

type API struct {
	Alerts *alerts.Engine
	Store  *store.Store
	Status *status.State
	Now    func() time.Time
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/current", a.current)
	mux.HandleFunc("GET /api/v1/history", a.history)
	mux.HandleFunc("GET /internal/health", a.health)
	mux.HandleFunc("GET /api/v1/incidents", a.incidents)
	mux.Handle("GET /", dashboard.Handler())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code string) {
	write(w, status, model.APIError{Code: code, Message: http.StatusText(status), RequestID: model.ID()})
}
func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}
func (a *API) current(w http.ResponseWriter, r *http.Request) {
	now := a.now()
	snap := a.Status.Snapshot(now)
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	out := map[string]any{"server_time": now.UTC(), "installation_status": snap.State, "chiller_activity": "unknown", "power_monitoring_enabled": !snap.PowerDisabled}
	for _, name := range model.PublicMetrics {
		if snap.PowerDisabled && (name == "power_w" || name == "current_a" || name == "voltage_v" || name == "energy_total_wh") {
			out[name] = model.PublicValue{Status: "unavailable"}
			continue
		}
		attempt, e := a.Store.Latest(ctx, name, false)
		if e != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		last, e := a.Store.Latest(ctx, name, true)
		if e != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		v := model.PublicValue{Value: last.Metric.Value, Observed: last.Observed, Status: "unavailable"}
		if last.Metric.Valid() {
			v.Status = "stale"
			if last.Boot == snap.Boot && snap.Health.Clock && last.Observed != nil {
				age := float64(snap.Uptime-last.Uptime) / 1000
				if age < 0 {
					age = 0
				}
				v.Age = &age
				limit := 20.0
				if strings.HasPrefix(name, "power_") || name == "current_a" || name == "voltage_v" {
					limit = 15
				}
				if name == "energy_total_wh" {
					limit = 120
				}
				if age <= limit && attempt.Metric.Valid() {
					v.Status = "ok"
				}
			}
		}
		out[name] = v
		if v.Status != "ok" && snap.State != "starting" {
			out["installation_status"] = "degraded"
		}
	}
	write(w, 200, out)
}
func (a *API) history(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name := q.Get("metric")
	valid := name == "energy_delta_wh"
	for _, n := range model.PublicMetrics {
		if n == name && n != "energy_total_wh" {
			valid = true
		}
	}
	from, e1 := time.Parse(time.RFC3339Nano, q.Get("from"))
	to, e2 := time.Parse(time.RFC3339Nano, q.Get("to"))
	res := q.Get("resolution")
	res, resolutionError := store.HistoryResolution(res, from, to, a.now())
	if !valid || e1 != nil || e2 != nil || resolutionError != nil {
		fail(w, 422, "unsupported_history_range")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	var points []model.Point
	var e error
	if res == "raw" {
		points, e = a.Store.History(ctx, name, from, to)
	} else {
		points, e = a.Store.Aggregate(ctx, name, res, from, to)
	}
	if e != nil {
		if e.Error() == "history point limit exceeded" {
			fail(w, 422, "history_point_limit")
		} else {
			fail(w, 503, "storage_unavailable")
		}
		return
	}
	write(w, 200, model.History{Metric: name, Resolution: res, From: from.UTC(), To: to.UTC(), Points: points})
}
func (a *API) health(w http.ResponseWriter, r *http.Request) {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil || !net.ParseIP(host).IsLoopback() {
		fail(w, 403, "loopback_required")
		return
	}
	v := a.Status.Snapshot(a.now())
	write(w, 200, map[string]any{"role": "pi", "state": v.State, "storage_writable": v.Health.Storage, "last_completed_cycle_at": v.LastCompleted})
}

func (a *API) incidents(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			fail(w, 422, "invalid_limit")
			return
		}
		limit = n
	}
	engine := a.Alerts
	if engine == nil {
		engine = &alerts.Engine{Store: a.Store}
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	result, err := engine.Incidents(ctx, limit)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	write(w, 200, result)
}
