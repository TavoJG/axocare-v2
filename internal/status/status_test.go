package status

import (
	"github.com/octaviojg/axocare-v2/internal/model"
	"testing"
	"time"
)

func TestClockAndFreshness(t *testing.T) {
	start := time.Now()
	s := New("boot", start)
	if s.Snapshot(start).State != "starting" {
		t.Fatal("startup state")
	}
	s.ObserveClock(start, true)
	if s.Clock() {
		t.Fatal("clock trusted before continuity")
	}
	s.ObserveClock(start.Add(30*time.Second), true)
	if !s.Clock() {
		t.Fatal("coherent clock not accepted")
	}
	m := map[string]model.Metric{}
	for _, n := range model.SensorMetrics {
		m[n] = model.Number(1)
	}
	s.Complete(model.Sample{Kind: "sensor", Metrics: m}, start)
	for _, n := range model.PowerMetrics {
		m[n] = model.Number(1)
	}
	s.Complete(model.Sample{Kind: "power", Metrics: m}, start)
	if s.Snapshot(start).State != "ok" {
		t.Fatal("valid state degraded")
	}
	if s.Snapshot(start.Add(21*time.Second)).State != "degraded" {
		t.Fatal("stale inputs appear healthy")
	}
	s.ObserveClock(start.Add(time.Minute), false)
	if s.Clock() {
		t.Fatal("lost synchronization ignored")
	}
	s.Storage(false)
	if s.Snapshot(start).Health.Storage {
		t.Fatal("storage error lost")
	}
}
func TestClockJumpResetsTrust(t *testing.T) {
	start := time.Now().UTC()
	s := New("boot", start)
	s.observeClock(start, 0, true)
	s.observeClock(start.Add(30*time.Second), 30*time.Second, true)
	if !s.Clock() {
		t.Fatal("coherent clock rejected")
	}
	s.observeClock(start.Add(70*time.Second), 60*time.Second, true)
	if s.Clock() {
		t.Fatal("wall clock jump remained trusted")
	}
	s.observeClock(start.Add(100*time.Second), 90*time.Second, true)
	if s.Clock() {
		t.Fatal("clock restored before two coherent reports")
	}
	s.observeClock(start.Add(130*time.Second), 120*time.Second, true)
	if !s.Clock() {
		t.Fatal("clock did not recover")
	}
}
