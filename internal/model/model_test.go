package model

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"os"
)

func TestTelemetryRoundTripAndExamples(t *testing.T) {
	raw, e := os.ReadFile("../../api/examples/telemetry-live.yaml")
	if e != nil {
		t.Fatal(e)
	}
	var wire map[string]any
	if e = yaml.Unmarshal(raw, &wire); e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(wire)
	if e != nil {
		t.Fatal(e)
	}
	var batch Batch
	if e = json.Unmarshal(b, &batch); e != nil {
		t.Fatal(e)
	}
	if len(batch.IDs()) != 2 || batch.Sensors[0].Kind != "sensor" || batch.Power[0].Kind != "power" {
		t.Fatal("wire kinds lost")
	}
	out, e := json.Marshal(batch)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(out), `"Metrics"`) || !strings.Contains(string(out), `"water_raw_c"`) {
		t.Fatal("incorrect flattened schema")
	}
	v := batch.Sensors[0]
	v.Sequence = 1<<54 + 1
	b, e = json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	var round Sample
	json.Unmarshal(b, &round)
	if round.Sequence != v.Sequence {
		t.Fatal("int64 sequence lost precision")
	}
}
func TestQualityAndUUID(t *testing.T) {
	for name, m := range map[string]Metric{"room_humidity_percent": Number(101), "current_a": Number(-1), "room_pressure_hpa": Number(0)} {
		if Check(name, m).Valid() {
			t.Fatal("out-of-range metric accepted")
		}
	}
	if Number(math.NaN()).Valid() || Number(math.Inf(1)).Valid() {
		t.Fatal("nonfinite accepted")
	}
	if !Check("power_w", Number(-1)).Valid() {
		t.Fatal("signed power rejected")
	}
	id := ID()
	if len(id) != 36 || id[14] != '4' || id == ID() {
		t.Fatal("invalid identity")
	}
}
