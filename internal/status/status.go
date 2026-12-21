// Package status maintains a bounded in-memory health snapshot independently of SQLite.
package status

import (
	"sync"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/store"
)

type State struct {
	mu                                             sync.RWMutex
	Boot                                           string
	Start                                          time.Time
	storage, clock, completed, suspended, pressure bool
	powerDisabled                                  bool
	lastCompleted                                  *time.Time
	water, ambient, power                          time.Time
	stats                                          store.Stats
	previous                                       time.Time
	previousUptime                                 time.Duration
	coherent                                       int
}
type Snapshot struct {
	Health        model.Health
	Boot          string
	Uptime        int64
	State         string
	LastCompleted *time.Time
	Suspended     bool
	Pressure      bool
	PowerDisabled bool
}

func New(boot string, start time.Time) *State { return &State{Boot: boot, Start: start, storage: true} }
func (s *State) ObserveClock(now time.Time, synchronized bool) {
	s.observeClock(now, now.Sub(s.Start), synchronized)
}
func (s *State) observeClock(now time.Time, uptime time.Duration, synchronized bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	coherent := synchronized
	if !s.previous.IsZero() {
		wall := now.Round(0).Sub(s.previous.Round(0))
		mono := uptime - s.previousUptime
		d := wall - mono
		if d > 5*time.Second || d < -5*time.Second {
			coherent = false
		}
	}
	if coherent {
		s.coherent++
	} else {
		s.coherent = 0
	}
	s.clock = s.coherent >= 2
	s.previous = now
	s.previousUptime = uptime
}
func (s *State) SetPowerDisabled(disabled bool) {
	s.mu.Lock()
	s.powerDisabled = disabled
	s.mu.Unlock()
}
func (s *State) Clock() bool         { s.mu.RLock(); defer s.mu.RUnlock(); return s.clock }
func (s *State) Storage(ok bool)     { s.mu.Lock(); s.storage = ok; s.mu.Unlock() }
func (s *State) Stats(v store.Stats) { s.mu.Lock(); s.stats = v; s.mu.Unlock() }
func (s *State) Suspend()            { s.mu.Lock(); s.suspended = true; s.mu.Unlock() }
func (s *State) Pressure(v bool)     { s.mu.Lock(); s.pressure = v; s.mu.Unlock() }
func (s *State) Complete(v model.Sample, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completed = true
	t := now.UTC()
	s.lastCompleted = &t
	if v.Kind == "sensor" {
		if v.Metrics["water_temperature_c"].Valid() {
			s.water = now
		}
		if v.Metrics["room_temperature_c"].Valid() && v.Metrics["room_humidity_percent"].Valid() && v.Metrics["room_pressure_hpa"].Valid() {
			s.ambient = now
		}
	} else if v.Metrics["power_w"].Valid() && v.Metrics["current_a"].Valid() && v.Metrics["voltage_v"].Valid() {
		s.power = now
	}
}
func (s *State) Snapshot(now time.Time) Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	age := func(t time.Time) *float64 {
		if t.IsZero() {
			return nil
		}
		v := now.Sub(t).Seconds()
		if v < 0 {
			v = 0
		}
		return &v
	}
	h := model.Health{Clock: s.clock, Storage: s.storage, WaterAge: age(s.water), AmbientAge: age(s.ambient), PowerAge: age(s.power), QueueBytes: s.stats.Bytes, QueueCount: s.stats.Count, Lost: s.stats.Lost}
	state := "ok"
	if !s.completed {
		state = "starting"
	} else if !s.storage || !s.clock || s.suspended || s.pressure || h.WaterAge == nil || h.AmbientAge == nil || (!s.powerDisabled && h.PowerAge == nil) || (h.WaterAge != nil && *h.WaterAge > 20) || (h.AmbientAge != nil && *h.AmbientAge > 20) || (!s.powerDisabled && h.PowerAge != nil && *h.PowerAge > 15) {
		state = "degraded"
	}
	return Snapshot{Health: h, Boot: s.Boot, Uptime: now.Sub(s.Start).Milliseconds(), State: state, LastCompleted: s.lastCompleted, Suspended: s.suspended, Pressure: s.pressure, PowerDisabled: s.powerDisabled}
}
