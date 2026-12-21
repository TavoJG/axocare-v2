package service

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TavoJG/axocare-v2/internal/acquire"
	"github.com/TavoJG/axocare-v2/internal/config"
	"github.com/TavoJG/axocare-v2/internal/diagnostics"
	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/status"
	"github.com/TavoJG/axocare-v2/internal/store"
)

func TestSensorWorkerPreservesWaterWhenAmbientFails(t *testing.T) {
	db, e := store.Open(filepath.Join(t.TempDir(), "pi.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	now := time.Now()
	state := status.New(model.ID(), now)
	state.ObserveClock(now, true)
	state.ObserveClock(now.Add(time.Second), true)
	a := &App{Config: config.Defaults(), Store: db, Status: state, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Water: &acquire.Bounded[model.Metric]{Read: func(context.Context) model.Metric { return model.Number(18.5) }}, Ambient: &acquire.Bounded[map[string]model.Metric]{Read: func(context.Context) map[string]model.Metric { return nil }}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); a.sensors(ctx) }()
	deadline := time.After(2 * time.Second)
	for {
		stats, e := db.Stats(context.Background())
		if e != nil {
			t.Fatal(e)
		}
		if stats.Count > 0 {
			break
		}
		select {
		case <-deadline:
			cancel()
			t.Fatal("sensor sample not stored")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
	water, e := db.Latest(context.Background(), "water_temperature_c", false)
	if e != nil || !water.Metric.Valid() || *water.Metric.Value != 18.5 {
		t.Fatal("ambient error blocked water persistence")
	}
	ambient, e := db.Latest(context.Background(), "room_temperature_c", false)
	if e != nil || ambient.Metric.Valid() {
		t.Fatal("ambient failure was fabricated as valid")
	}
	if a.sample("power", now, map[string]model.Metric{}).Sequence != 2 {
		t.Fatal("sequence is not shared across acquisition paths")
	}
}

func TestPowerWorkerSamplesEnergyOnlyOnItsCadence(t *testing.T) {
	var energyRequests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rpc/EM1Data.GetStatus" {
			energyRequests.Add(1)
			io.WriteString(w, `{"total_act_energy":42}`)
		} else {
			io.WriteString(w, `{"act_power":75,"current":0.7,"voltage":120}`)
		}
	}))
	defer srv.Close()
	db, e := store.Open(filepath.Join(t.TempDir(), "pi.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	c := config.Defaults()
	c.PowerInterval = 20 * time.Millisecond
	a := &App{Config: c, Store: db, Status: status.New(model.ID(), time.Now()), Shelly: acquire.NewShelly(srv.URL), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); a.power(ctx) }()
	for {
		st, err := db.Stats(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if st.Count >= 3 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("power worker did not produce samples")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	<-done
	st, e := db.Stats(context.Background())
	if e != nil || st.Count < 2 {
		t.Fatalf("power acquisition failed: %+v %v", st, e)
	}
	if energyRequests.Load() != 1 {
		t.Fatal("energy read at instantaneous power cadence")
	}
	last, e := db.Latest(context.Background(), "energy_total_wh", false)
	if e != nil || !last.Metric.Valid() || *last.Metric.Value != 42 {
		t.Fatal("unscheduled energy reads invalidated the real counter")
	}
}

func TestHumidityFailuresDoNotStopAcquisitionOrDiagnostics(t *testing.T) {
	for _, fault := range []string{"missing", "humidity-only", "blocked"} {
		t.Run(fault, func(t *testing.T) {
			db, err := store.Open(filepath.Join(t.TempDir(), "pi.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			shelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/rpc/EM1Data.GetStatus" {
					io.WriteString(w, `{"total_act_energy":42}`)
				} else {
					io.WriteString(w, `{"act_power":75,"current":0.7,"voltage":120}`)
				}
			}))
			defer shelly.Close()
			now := time.Now()
			state := status.New(model.ID(), now)
			state.ObserveClock(now, true)
			state.ObserveClock(now.Add(time.Millisecond), true)
			healthy := func() map[string]model.Metric {
				return map[string]model.Metric{"room_temperature_c": model.Number(24), "room_humidity_percent": model.Number(50), "room_pressure_hpa": model.Number(1006)}
			}
			var failing atomic.Bool
			failing.Store(true)
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			defer unblock()
			var waterReads atomic.Int64
			ambient := &acquire.Bounded[map[string]model.Metric]{Read: func(context.Context) map[string]model.Metric {
				if !failing.Load() {
					return healthy()
				}
				if fault == "blocked" {
					<-release
					return healthy()
				}
				readings := healthy()
				readings["room_humidity_percent"] = model.Invalid("error")
				if fault == "missing" {
					readings["room_temperature_c"] = model.Invalid("error")
				}
				return readings
			}}
			c := config.Defaults()
			c.SensorInterval = 20 * time.Millisecond
			c.PowerInterval = 20 * time.Millisecond
			app := &App{Config: c, Store: db, Status: state, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Shelly: acquire.NewShelly(shelly.URL), Ambient: ambient, Water: &acquire.Bounded[model.Metric]{Read: func(context.Context) model.Metric { return model.Number(18 + float64(waterReads.Add(1))/1000) }}}
			ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
			defer cancel()
			done := make(chan struct{})
			go func() {
				var wg sync.WaitGroup
				wg.Add(2)
				go func() { defer wg.Done(); app.sensors(ctx) }()
				go func() { defer wg.Done(); app.power(ctx) }()
				wg.Wait()
				close(done)
			}()
			defer func() {
				cancel()
				unblock()
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Error("workers did not shut down")
				}
			}()
			await := func(label string, predicate func() bool) {
				t.Helper()
				ticker := time.NewTicker(5 * time.Millisecond)
				defer ticker.Stop()
				for !predicate() {
					select {
					case <-ctx.Done():
						t.Fatalf("timed out waiting for %s", label)
					case <-ticker.C:
					}
				}
			}
			await("multiple persisted water readings during humidity failure", func() bool {
				v, e := db.Latest(ctx, "water_temperature_c", false)
				return e == nil && v.Metric.Valid() && *v.Metric.Value >= 18.003
			})
			humidity, err := db.Latest(ctx, "room_humidity_percent", false)
			if err != nil || humidity.Metric.Value != nil || humidity.Metric.Quality != "error" {
				t.Fatalf("humidity failure not persisted: %+v %v", humidity, err)
			}
			await("independent Shelly readings", func() bool {
				v, e := db.Latest(ctx, "power_w", false)
				return e == nil && v.Metric.Valid() && *v.Metric.Value == 75
			})
			if fault != "blocked" {
				pressure, e := db.Latest(ctx, "room_pressure_hpa", false)
				if e != nil || !pressure.Metric.Valid() {
					t.Fatal("chip-local humidity failure discarded pressure")
				}
			}
			stats, err := db.Stats(ctx)
			if err != nil || stats.Count < 3 {
				t.Fatal("outbound measurements stopped accumulating")
			}
			api := &diagnostics.API{Store: db, Status: state}
			req := httptest.NewRequest("GET", "/internal/health", nil)
			req.RemoteAddr = "127.0.0.1:12345"
			response := httptest.NewRecorder()
			api.Handler().ServeHTTP(response, req)
			var health struct {
				State   string `json:"state"`
				Storage bool   `json:"storage_writable"`
			}
			if err = json.Unmarshal(response.Body.Bytes(), &health); err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusOK || health.State != "degraded" || !health.Storage {
				t.Fatalf("humidity fault made the service unavailable: %d %s", response.Code, response.Body)
			}
			select {
			case <-done:
				t.Fatal("workers exited on a humidity fault")
			default:
			}
			failing.Store(false)
			unblock()
			await("humidity recovery without worker restart", func() bool {
				v, e := db.Latest(ctx, "room_humidity_percent", false)
				return e == nil && v.Metric.Valid() && *v.Metric.Value == 50
			})
			await("healthy acquisition after recovery", func() bool { return state.Snapshot(time.Now()).State == "ok" })
		})
	}
}

func TestLocalOnlyRunDoesNotReadRemoteCredentialsOrQueueSamples(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rpc/EM1Data.GetStatus" {
			io.WriteString(w, `{"total_act_energy":42}`)
		} else {
			io.WriteString(w, `{"act_power":75,"current":0.7,"voltage":120}`)
		}
	}))
	defer srv.Close()
	c := config.Defaults()
	c.Device = "aquarium-1"
	c.UploadEnabled = false
	c.TokenFile = filepath.Join(t.TempDir(), "does-not-exist")
	c.UploadURL = ""
	c.Database = filepath.Join(t.TempDir(), "local.db")
	c.Listen = "127.0.0.1:0"
	c.WaterID = "28-000000000001"
	c.W1Root = t.TempDir()
	c.I2CBus = filepath.Join(t.TempDir(), "missing-bus")
	c.ShellyURL = srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := Run(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatalf("local runtime required remote configuration: %v", err)
	}
	db, err := store.Open(c.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stats, err := db.Stats(context.Background())
	if err != nil || stats.Count != 0 {
		t.Fatalf("local runtime created remote backlog: %+v %v", stats, err)
	}
	reading, err := db.Latest(context.Background(), "power_w", true)
	if err != nil || !reading.Metric.Valid() {
		t.Fatalf("local runtime failed to persist acquisition: %+v %v", reading, err)
	}
}

func TestShellyDisabledStartsNoPowerWorker(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, `{}`) }))
	defer srv.Close()
	c := config.Defaults()
	c.Device = "aquarium-1"
	c.UploadEnabled = false
	c.ShellyEnabled = false
	c.ShellyURL = srv.URL
	c.Database = filepath.Join(t.TempDir(), "local.db")
	c.Listen = "127.0.0.1:0"
	c.WaterID = "28-000000000001"
	c.W1Root = t.TempDir()
	c.I2CBus = filepath.Join(t.TempDir(), "missing-bus")
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := Run(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatal("disabled Shelly was polled")
	}
}
