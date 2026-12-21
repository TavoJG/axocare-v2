package alerts

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/status"
	"github.com/TavoJG/axocare-v2/internal/store"
)

func engine(t *testing.T) *Engine {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "pi.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &Engine{Store: db}
}
func evidence(up int64, value float64, seq int64) (status.Snapshot, model.Sample) {
	age := 0.0
	now := time.Unix(1800000000, 0).Add(time.Duration(up) * time.Millisecond)
	snap := status.Snapshot{Boot: "boot", Uptime: up, Health: model.Health{Clock: true, Storage: true, WaterAge: &age, PowerAge: &age, AmbientAge: &age}}
	return snap, model.Sample{ID: model.ID(), Boot: "boot", Sequence: seq, Uptime: up, Kind: "sensor", Observed: &now, Metrics: map[string]model.Metric{"water_temperature_c": model.Number(value)}}
}
func evaluate(t *testing.T, e *Engine, up int64, value float64, seq int64) {
	t.Helper()
	snap, v := evidence(up, value, seq)
	if err := e.Evaluate(context.Background(), *v.Observed, snap, []model.Sample{v}); err != nil {
		t.Fatal(err)
	}
}
func TestHighThresholdPersistenceGapRecoveryAndRestart(t *testing.T) {
	e := engine(t)
	ctx := context.Background()
	for i := int64(0); i < 7; i++ {
		evaluate(t, e, i*10000, 20.5, i+1)
	}
	rows, _ := e.Incidents(ctx, 100)
	if len(rows) != 0 {
		t.Fatal("threshold equality triggered")
	}
	for i := int64(7); i < 13; i++ {
		evaluate(t, e, i*10000, 21, i+1)
	}
	rows, _ = e.Incidents(ctx, 100)
	if len(rows) != 0 {
		t.Fatal("trigger before 60 seconds")
	}
	evaluate(t, e, 160000, 21, 14) // gap resets pending continuity
	for i := int64(17); i <= 22; i++ {
		evaluate(t, e, i*10000, 21, i-2)
	}
	rows, _ = e.Incidents(ctx, 100)
	if len(rows) != 1 || rows[0].State != "firing" {
		t.Fatalf("high trigger missing: %+v", rows)
	}
	// Engine recreation restores firing state; an invalid observation cannot recover it.
	e = &Engine{Store: e.Store}
	snap, v := evidence(230000, 19, 21)
	v.Metrics["water_temperature_c"] = model.Invalid("error")
	if err := e.Evaluate(ctx, *v.Observed, snap, []model.Sample{v}); err != nil {
		t.Fatal(err)
	}
	for i := int64(24); i <= 30; i++ {
		evaluate(t, e, i*10000, 20, i-2)
	}
	rows, _ = e.Incidents(ctx, 100)
	if len(rows) != 1 || rows[0].State != "resolved" {
		t.Fatalf("fresh recovery missing: %+v", rows)
	}
	var message string
	e.Store.Database().QueryRow(`SELECT message FROM notifications WHERE kind='opening'`).Scan(&message)
	if !strings.Contains(message, "historical") {
		t.Fatal("undelivered opening was presented as currently firing")
	}
	var recoveries int
	e.Store.Database().QueryRow(`SELECT COUNT(*) FROM notifications WHERE kind='recovery'`).Scan(&recoveries)
	if recoveries != 0 {
		t.Fatal("recovery queued before delivered opening")
	}
}
func TestLowAlertSensorFailureAndReplay(t *testing.T) {
	e := engine(t)
	ctx := context.Background()
	for i := int64(0); i <= 30; i++ {
		evaluate(t, e, i*10000, 13, i+1)
	}
	rows, _ := e.Incidents(ctx, 100)
	if len(rows) != 1 || rows[0].Rule != "temperature_low" {
		t.Fatalf("low alert missing: %+v", rows)
	}
	snap, v := evidence(400000, 22, 40)
	v.Observed = nil
	age := 80.0
	snap.Health.WaterAge = &age
	if err := e.Evaluate(ctx, time.Now(), snap, []model.Sample{v}); err != nil {
		t.Fatal(err)
	}
	rows, _ = e.Incidents(ctx, 100)
	if len(rows) != 2 {
		t.Fatalf("sensor missing rule absent: %+v", rows)
	}
	snap.Boot = "next-boot"
	snap.Uptime = 0
	if err := e.Evaluate(ctx, time.Now(), snap, []model.Sample{v}); err != nil {
		t.Fatal(err)
	}
	rows, _ = e.Incidents(ctx, 100)
	for _, row := range rows {
		if row.Rule == "temperature_high" {
			t.Fatal("old boot replay triggered")
		}
	}
}
func TestDeliveryProviderValidationRetriesRemindersAndMaintenance(t *testing.T) {
	e := engine(t)
	for i := int64(0); i <= 6; i++ {
		evaluate(t, e, i*10000, 22, i+1)
	}
	var accepted atomic.Bool
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("priority") != "1" {
			t.Error("high priority lost")
		}
		if accepted.Load() {
			io.WriteString(w, `{"status":1}`)
		} else {
			io.WriteString(w, `{"status":0}`)
		}
	}))
	defer server.Close()
	now := time.Unix(1800000060, 0)
	snap, _ := evidence(60000, 22, 7)
	sender := Sender{Engine: e, Endpoint: server.URL, Client: server.Client(), Credentials: Credentials{Token: "token", User: "user"}}
	if err := sender.Deliver(context.Background(), now, snap); err == nil {
		t.Fatal("provider application failure accepted")
	}
	if err := sender.Deliver(context.Background(), now.Add(time.Second), snap); err != nil || calls.Load() != 1 {
		t.Fatalf("backoff ignored: calls=%d err=%v", calls.Load(), err)
	}
	accepted.Store(true)
	if err := sender.Deliver(context.Background(), now.Add(time.Minute), snap); err != nil {
		t.Fatal(err)
	}
	snap.Uptime += int64(22 * time.Minute / time.Millisecond)
	if err := e.Evaluate(context.Background(), now.Add(22*time.Minute), snap, nil); err != nil {
		t.Fatal(err)
	}
	e.Store.Database().Exec(`INSERT INTO metadata(key,value) VALUES('maintenance_until',?)`, now.Add(time.Hour).Format(time.RFC3339Nano))
	if err := sender.Deliver(context.Background(), now.Add(22*time.Minute), snap); err != nil || calls.Load() != 2 {
		t.Fatal("maintenance suppression failed")
	}
	e.Store.Database().Exec(`DELETE FROM metadata WHERE key='maintenance_until'`)
	if err := sender.Deliver(context.Background(), now.Add(22*time.Minute), snap); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatal("reminder not delivered")
	}
}
func TestPrivatePushoverCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pushover.json")
	raw := `{"token":"` + strings.Repeat("a", 30) + `","user":"` + strings.Repeat("b", 30) + `"}`
	os.WriteFile(path, []byte(raw), 0600)
	if _, err := ReadCredentials(path); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, 0644)
	if _, err := ReadCredentials(path); err == nil {
		t.Fatal("public credential accepted")
	}
}

func TestDisabledShellyDoesNotFireOrSendMissingIncident(t *testing.T) {
	e := engine(t)
	snap, _ := evidence(120000, 18, 1)
	snap.Health.PowerAge = nil
	snap.PowerDisabled = true
	now := time.Unix(1800000120, 0)
	if err := e.Evaluate(context.Background(), now, snap, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := e.Incidents(context.Background(), 100)
	if err != nil || len(rows) != 0 {
		t.Fatalf("disabled Shelly fired: %+v %v", rows, err)
	}
	snap.PowerDisabled = false
	if err := e.Evaluate(context.Background(), now, snap, nil); err != nil {
		t.Fatal(err)
	}
	rows, _ = e.Incidents(context.Background(), 100)
	if len(rows) != 1 || rows[0].Rule != "shelly_unavailable" {
		t.Fatal("reenabled missing Shelly did not fire")
	}
	snap.PowerDisabled = true
	sender := Sender{Engine: e, Endpoint: "http://127.0.0.1:1"}
	if err := sender.Deliver(context.Background(), now, snap); err != nil {
		t.Fatal("disabled Shelly notification was attempted")
	}
	rows, _ = e.Incidents(context.Background(), 100)
	if rows[0].State != "firing" {
		t.Fatal("disabling Shelly fabricated recovery")
	}
}
