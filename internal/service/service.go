// Package service supervises independent local acquisition and telemetry workers.
package service

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TavoJG/axocare-v2/internal/acquire"
	"github.com/TavoJG/axocare-v2/internal/alerts"
	"github.com/TavoJG/axocare-v2/internal/config"
	"github.com/TavoJG/axocare-v2/internal/diagnostics"
	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/status"
	"github.com/TavoJG/axocare-v2/internal/store"
	"github.com/TavoJG/axocare-v2/internal/syncer"
)

type App struct {
	Config   config.Config
	Store    *store.Store
	Status   *status.State
	Water    *acquire.Bounded[model.Metric]
	Ambient  *acquire.Bounded[map[string]model.Metric]
	Shelly   *acquire.Shelly
	Log      *slog.Logger
	sequence atomic.Int64
}

func (a *App) sample(kind string, now time.Time, metrics map[string]model.Metric) model.Sample {
	v := model.Sample{ID: model.ID(), Boot: a.Status.Boot, Sequence: a.sequence.Add(1), Uptime: now.Sub(a.Status.Start).Milliseconds(), Kind: kind, Metrics: metrics}
	if a.Status.Clock() {
		t := now.UTC()
		v.Observed = &t
	}
	if kind == "sensor" {
		v.Calibration = model.Calibration
	}
	return v
}
func (a *App) save(ctx context.Context, v model.Sample, now time.Time) {
	a.Status.Complete(v, now)
	writeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	e := a.Store.SaveWithQueue(writeCtx, v, now, a.Config.UploadEnabled)
	a.Status.Storage(e == nil)
	if e != nil {
		a.Log.Error("sample persistence failed", "kind", v.Kind)
	}
}
func (a *App) sensors(ctx context.Context) {
	tick := time.NewTicker(a.Config.SensorInterval)
	defer tick.Stop()
	for {
		now := time.Now()
		v := a.sample("sensor", now, nil)
		readctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		water := make(chan model.Metric, 1)
		ambient := make(chan map[string]model.Metric, 1)
		go func() {
			v, e := a.Water.Get(readctx)
			if e != nil {
				v = model.Invalid("error")
			}
			water <- v
		}()
		go func() {
			v, e := a.Ambient.Get(readctx)
			if e != nil {
				v = map[string]model.Metric{}
			}
			ambient <- v
		}()
		w := <-water
		room := <-ambient
		cancel()
		if ctx.Err() != nil {
			return
		}
		m := map[string]model.Metric{"water_raw_c": w, "water_temperature_c": w}
		for _, name := range []string{"room_temperature_c", "room_humidity_percent", "room_pressure_hpa"} {
			v, ok := room[name]
			if !ok {
				v = model.Invalid("error")
			}
			m[name] = v
		}
		v.Metrics = m
		a.save(ctx, v, now)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (a *App) power(ctx context.Context) {
	tick := time.NewTicker(a.Config.PowerInterval)
	defer tick.Stop()
	var nextEnergy time.Time
	for {
		now := time.Now()
		v := a.sample("power", now, nil)
		metrics := a.Shelly.Power(ctx)
		energyAttempt := !now.Before(nextEnergy)
		if energyAttempt {
			metrics["energy_total_wh"] = a.Shelly.Energy(ctx)
			nextEnergy = now.Add(a.Config.EnergyInterval)
		}
		if ctx.Err() != nil {
			return
		}
		v.Metrics = metrics
		v.EnergyAttempt = energyAttempt
		a.save(ctx, v, now)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (a *App) maintenance(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			mc, cancel := context.WithTimeout(ctx, 6*time.Second)
			p, e := a.Store.Maintain(mc, a.Config.Database, store.Budgets{PreserveQueue: !a.Config.UploadEnabled, Retention: a.Config.Retention, QueueBytes: a.Config.QueueBytes, DatabaseBytes: a.Config.DatabaseBytes, ReserveBytes: a.Config.ReserveBytes}, now)
			cancel()
			if stats, err := a.Store.Stats(ctx); err == nil {
				a.Status.Stats(stats)
			}
			a.Status.Pressure(p.Warning || p.Critical)
			if e != nil {
				a.Status.Storage(false)
				a.Log.Error("storage maintenance failed")
			} else if p.Warning {
				a.Log.Warn("storage budget pressure", "database_bytes", p.DatabaseBytes, "queue_bytes", p.QueueBytes, "free_bytes", p.FreeBytes)
			}
		}
	}
}
func (a *App) clock(ctx context.Context) {
	a.Status.ObserveClock(time.Now(), synchronized())
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			a.Status.ObserveClock(now, synchronized())
		}
	}
}
func Run(ctx context.Context, c config.Config, log *slog.Logger) error {
	var token string
	var e error
	if c.UploadEnabled {
		token, e = config.ReadToken(c.TokenFile)
		if e != nil {
			return e
		}
	}
	var credentials alerts.Credentials
	if c.AlertsEnabled {
		credentials, e = alerts.ReadCredentials(c.PushoverFile)
		if e != nil {
			return e
		}
	}
	if e = os.MkdirAll(filepath.Dir(c.Database), 0700); e != nil {
		return e
	}
	db, e := store.Open(c.Database)
	if e != nil {
		return e
	}
	defer db.Close()
	if e = db.BindDevice(ctx, c.Device); e != nil {
		return e
	}
	start := time.Now()
	state := status.New(model.ID(), start)
	state.SetPowerDisabled(!c.ShellyEnabled)
	water := acquire.Water{Root: c.W1Root, ID: c.WaterID}
	ambient := &acquire.Ambient{Bus: &acquire.LinuxBus{Path: c.I2CBus}, AHTAddress: c.AHTAddress, BMPAddress: c.BMPAddress}
	a := &App{Config: c, Store: db, Status: state, Water: &acquire.Bounded[model.Metric]{Read: water.Read}, Ambient: &acquire.Bounded[map[string]model.Metric]{Read: ambient.Read}, Shelly: acquire.NewShelly(c.ShellyURL), Log: log}
	listener, e := net.Listen("tcp", c.Listen)
	if e != nil {
		return e
	}
	defer listener.Close()
	engine := &alerts.Engine{Store: db}
	api := &diagnostics.API{Store: db, Status: state, Alerts: engine}
	server := &http.Server{Handler: api.Handler(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	sender := &syncer.Sender{Store: db, Status: state, URL: c.UploadURL, Device: c.Device, Token: token, Interval: c.UploadInterval, Client: syncer.Client(), Log: log}
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	workers := []func(context.Context){a.clock, a.sensors, a.maintenance}
	if c.ShellyEnabled {
		workers = append(workers, a.power)
	}
	if c.UploadEnabled {
		workers = append(workers, sender.Run)
	}
	if c.AlertsEnabled {
		workers = append(workers, func(ctx context.Context) {
			tick := time.NewTicker(5 * time.Second)
			defer tick.Stop()
			for {
				now := time.Now()
				evaluateCtx, stop := context.WithTimeout(ctx, 3*time.Second)
				err := engine.Tick(evaluateCtx, now, state.Snapshot(now))
				stop()
				if err != nil && ctx.Err() == nil {
					log.Error("local alert evaluation failed")
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}, func(ctx context.Context) {
			delivery := &alerts.Sender{Engine: engine, Credentials: credentials}
			tick := time.NewTicker(5 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-tick.C:
					if err := delivery.Deliver(ctx, now, state.Snapshot(now)); err != nil && ctx.Err() == nil {
						log.Warn("notification delivery pending")
					}
				}
			}
		})
	}
	for _, work := range workers {
		wg.Add(1)
		go func(work func(context.Context)) { defer wg.Done(); work(workerCtx) }(work)
	}
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(listener) }()
	log.Info("Pi monitoring service started", "listen", c.Listen)
	var result error
	select {
	case <-ctx.Done():
	case result = <-errs:
		if errors.Is(result, http.ErrServerClosed) {
			result = nil
		}
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	_ = server.Shutdown(shutdown)
	wg.Wait()
	return result
}
