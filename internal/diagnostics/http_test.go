package diagnostics

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/status"
	"github.com/TavoJG/axocare-v2/internal/store"
)

func setup(t *testing.T) (*API, time.Time) {
	t.Helper()
	s, e := store.Open(filepath.Join(t.TempDir(), "pi.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	now := time.Now()
	state := status.New("boot", now.Add(-time.Minute))
	state.ObserveClock(now.Add(-time.Second), true)
	state.ObserveClock(now, true)
	return &API{Store: s, Status: state, Now: func() time.Time { return now }}, now
}
func request(a *API, path, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	return w
}
func TestCurrentAndStalePreviousBoot(t *testing.T) {
	a, now := setup(t)
	m := map[string]model.Metric{}
	for _, n := range model.PowerMetrics {
		m[n] = model.Number(10)
	}
	when := now.UTC()
	sample := model.Sample{ID: model.ID(), Boot: "boot", Sequence: 1, Kind: "power", Uptime: 60000, Observed: &when, Metrics: m}
	if e := a.Store.Save(context.Background(), sample, now); e != nil {
		t.Fatal(e)
	}
	a.Status.Complete(sample, now)
	w := request(a, "/api/v1/current", "127.0.0.1:1234")
	var out map[string]json.RawMessage
	json.Unmarshal(w.Body.Bytes(), &out)
	var value model.PublicValue
	json.Unmarshal(out["power_w"], &value)
	if w.Code != 200 || value.Status != "ok" || *value.Value != 10 {
		t.Fatalf("current: %s", w.Body)
	}
	sample.ID = model.ID()
	sample.Sequence = 2
	sample.Metrics["power_w"] = model.Invalid("error")
	a.Store.Save(context.Background(), sample, now)
	w = request(a, "/api/v1/current", "127.0.0.1:1234")
	json.Unmarshal(w.Body.Bytes(), &out)
	json.Unmarshal(out["power_w"], &value)
	if value.Status != "stale" || *value.Value != 10 {
		t.Fatal("failed attempt hid stale status")
	}
	a.Status = status.New("new-boot", now)
	w = request(a, "/api/v1/current", "127.0.0.1:1234")
	json.Unmarshal(w.Body.Bytes(), &out)
	json.Unmarshal(out["voltage_v"], &value)
	if value.Status == "ok" || value.Age != nil {
		t.Fatal("old boot appeared fresh")
	}
}
func TestHistoryBoundsAndPrivateHealth(t *testing.T) {
	a, now := setup(t)
	q := url.Values{"metric": {"power_w"}, "from": {now.Add(-time.Hour).Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}}
	if w := request(a, "/api/v1/history?"+q.Encode(), "127.0.0.1:1"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	q.Set("resolution", "1m")
	if w := request(a, "/api/v1/history?"+q.Encode(), "127.0.0.1:1"); w.Code != 200 {
		t.Fatal("summary query rejected")
	}
	q.Set("resolution", "raw")
	q.Set("from", now.Add(-3*time.Hour).Format(time.RFC3339))
	if w := request(a, "/api/v1/history?"+q.Encode(), "127.0.0.1:1"); w.Code != 422 {
		t.Fatal("oversized range accepted")
	}
	if w := request(a, "/internal/health", "192.0.2.2:1"); w.Code != 403 {
		t.Fatal("health leaked to LAN")
	}
	a.Status.Storage(false)
	if w := request(a, "/internal/health", "127.0.0.1:1"); w.Code != 200 {
		t.Fatal("degraded process unreachable")
	}
	if w := request(a, "/internal/health", "[::1]:1"); w.Code != 200 {
		t.Fatal("IPv6 loopback rejected")
	}
}
func TestReadFailureDoesNotHideHealth(t *testing.T) {
	a, _ := setup(t)
	a.Store.Close()
	if w := request(a, "/api/v1/current", "127.0.0.1:1"); w.Code != 503 {
		t.Fatal("closed storage served as healthy")
	}
	if w := request(a, "/internal/health", "127.0.0.1:1"); w.Code != 200 {
		t.Fatal("health depends on database")
	}
}

func TestDisabledPowerIsExplicitAndUnavailable(t *testing.T) {
	a, now := setup(t)
	a.Status.SetPowerDisabled(true)
	metrics := map[string]model.Metric{}
	for _, name := range model.SensorMetrics {
		metrics[name] = model.Number(18)
	}
	value := model.Sample{ID: model.ID(), Boot: "boot", Sequence: 1, Kind: "sensor", Uptime: 60000, Observed: &now, Calibration: model.Calibration, Metrics: metrics}
	if err := a.Store.SaveWithQueue(context.Background(), value, now, false); err != nil {
		t.Fatal(err)
	}
	a.Status.Complete(value, now)
	w := request(a, "/api/v1/current", "127.0.0.1:1")
	var result struct {
		Enabled bool              `json:"power_monitoring_enabled"`
		State   string            `json:"installation_status"`
		Power   model.PublicValue `json:"power_w"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || result.Enabled || result.State != "ok" || result.Power.Status != "unavailable" || result.Power.Value != nil {
		t.Fatalf("disabled power response wrong: %s", w.Body)
	}
}
