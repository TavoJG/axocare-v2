// Package model defines the immutable telemetry contract and local read models.
package model

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

const Calibration = "uncalibrated-v1"

var SensorMetrics = []string{"water_raw_c", "water_temperature_c", "room_temperature_c", "room_humidity_percent", "room_pressure_hpa"}
var PowerMetrics = []string{"power_w", "current_a", "voltage_v", "energy_total_wh"}
var PublicMetrics = []string{"water_temperature_c", "room_temperature_c", "room_humidity_percent", "room_pressure_hpa", "power_w", "current_a", "voltage_v", "energy_total_wh"}

func ID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

type Metric struct {
	Value   *float64 `json:"value"`
	Quality string   `json:"quality"`
}

func Invalid(quality string) Metric { return Metric{Quality: quality} }
func Number(v float64) Metric {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return Invalid("error")
	}
	return Metric{&v, "ok"}
}
func (m Metric) Valid() bool {
	return m.Quality == "ok" && m.Value != nil && !math.IsNaN(*m.Value) && !math.IsInf(*m.Value, 0)
}
func Check(name string, m Metric) Metric {
	if !m.Valid() {
		if m.Quality == "unavailable" {
			return Invalid("unavailable")
		}
		return Invalid("error")
	}
	v := *m.Value
	if ((name == "current_a" || name == "voltage_v" || name == "energy_total_wh") && v < 0) || (name == "room_humidity_percent" && (v < 0 || v > 100)) || (name == "room_pressure_hpa" && v <= 0) {
		return Invalid("error")
	}
	return m
}

type Sample struct {
	ID            string            `json:"sample_id"`
	Boot          string            `json:"boot_id"`
	Sequence      int64             `json:"sequence"`
	Observed      *time.Time        `json:"observed_at"`
	Uptime        int64             `json:"uptime_ms"`
	Calibration   string            `json:"calibration_version,omitempty"`
	Kind          string            `json:"-"`
	Metrics       map[string]Metric `json:"-"`
	EnergyAttempt bool              `json:"-"`
}

func (s Sample) MarshalJSON() ([]byte, error) {
	type base Sample
	b, e := json.Marshal(base(s))
	if e != nil {
		return nil, e
	}
	var out map[string]json.RawMessage
	if e = json.Unmarshal(b, &out); e != nil {
		return nil, e
	}
	for k, v := range s.Metrics {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		out[k] = raw
	}
	return json.Marshal(out)
}
func (s *Sample) UnmarshalJSON(b []byte) error {
	type base Sample
	var v base
	if e := json.Unmarshal(b, &v); e != nil {
		return e
	}
	*s = Sample(v)
	var raw map[string]json.RawMessage
	if e := json.Unmarshal(b, &raw); e != nil {
		return e
	}
	s.Kind = "power"
	names := PowerMetrics
	if s.Calibration != "" {
		s.Kind = "sensor"
		names = SensorMetrics
	}
	s.Metrics = map[string]Metric{}
	for _, n := range names {
		var m Metric
		if e := json.Unmarshal(raw[n], &m); e != nil {
			return e
		}
		s.Metrics[n] = m
	}
	return nil
}

type Health struct {
	Clock      bool     `json:"clock_synchronized"`
	Storage    bool     `json:"storage_writable"`
	WaterAge   *float64 `json:"water_age_s"`
	AmbientAge *float64 `json:"ambient_age_s"`
	PowerAge   *float64 `json:"power_age_s"`
	QueueBytes int64    `json:"queue_bytes"`
	QueueCount int64    `json:"queue_count"`
	Lost       int64    `json:"lost_samples"`
}
type Batch struct {
	Version int        `json:"schema_version"`
	ID      string     `json:"batch_id"`
	Device  string     `json:"device_id"`
	Mode    string     `json:"mode"`
	Sent    *time.Time `json:"sent_at"`
	Health  Health     `json:"health"`
	Sensors []Sample   `json:"sensor_samples"`
	Power   []Sample   `json:"power_samples"`
}

func (b Batch) IDs() []string {
	ids := []string{}
	for _, s := range b.Sensors {
		ids = append(ids, s.ID)
	}
	for _, s := range b.Power {
		ids = append(ids, s.ID)
	}
	return ids
}

type Ack struct {
	ID         string    `json:"batch_id"`
	IDs        []string  `json:"accepted_sample_ids"`
	Duplicates int       `json:"duplicate_count"`
	Live       bool      `json:"live_accepted"`
	ServerTime time.Time `json:"server_time"`
}
type APIError struct {
	Code      string   `json:"code"`
	Message   string   `json:"message"`
	RequestID string   `json:"request_id"`
	Rejected  []string `json:"rejected_sample_ids,omitempty"`
}
type PublicValue struct {
	Value    *float64   `json:"value"`
	Observed *time.Time `json:"observed_at"`
	Age      *float64   `json:"age_s"`
	Status   string     `json:"status"`
}
type Point struct {
	Time     time.Time `json:"time"`
	Value    *float64  `json:"value"`
	Min      *float64  `json:"min"`
	Max      *float64  `json:"max"`
	Count    int       `json:"count"`
	Coverage float64   `json:"coverage"`
}
type History struct {
	Metric     string    `json:"metric"`
	Resolution string    `json:"resolution"`
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	Points     []Point   `json:"points"`
}
