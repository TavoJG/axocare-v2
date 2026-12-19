package acquire

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWaterParsing(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want float64
		ok   bool
	}{{"aa : crc=00 YES\naa t=18750\n", 18.75, true}, {"aa YES\naa t=-1000", -1, true}, {"aa NO\naa t=19000", 0, false}, {"aa YES\naa", 0, false}, {"aa YES\naa t=85000", 0, false}, {"aa YES\naa t=126000", 0, false}} {
		got, e := ParseWater(tc.raw)
		if (e == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Fatalf("%q: %v %v", tc.raw, got, e)
		}
	}
}
func TestShellyReadAndErrors(t *testing.T) {
	body := `{"act_power":75,"current":0.7,"voltage":120}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") != "0" {
			t.Error("missing component identity")
		}
		if r.URL.Path == "/rpc/EM1Data.GetStatus" {
			fmt.Fprint(w, `{"total_act_energy":1234.5}`)
		} else {
			fmt.Fprint(w, body)
		}
	}))
	defer srv.Close()
	s := NewShelly(srv.URL)
	v := s.Power(context.Background())
	if !v["power_w"].Valid() || *v["power_w"].Value != 75 || v["energy_total_wh"].Valid() {
		t.Fatalf("instantaneous: %+v", v)
	}
	if e := s.Energy(context.Background()); !e.Valid() || *e.Value != 1234.5 {
		t.Fatal("energy units changed")
	}
	body = `{"act_power":75,"current":-1,"voltage":null,"errors":["out_of_range:act_power"]}`
	v = s.Power(context.Background())
	if v["power_w"].Valid() || v["current_a"].Valid() || v["voltage_v"].Valid() {
		t.Fatal("invalid Shelly values accepted")
	}
	body = `{broken`
	if s.Power(context.Background())["power_w"].Valid() {
		t.Fatal("malformed Shelly accepted")
	}
}
func TestShellyTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	s := NewShelly(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if s.Power(ctx)["power_w"].Valid() {
		t.Fatal("timeout returned a reading")
	}
}
func TestBoundedHardwareCall(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	b := Bounded[int]{Read: func(context.Context) int { close(started); <-release; return 1 }}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, e := b.Get(ctx); e == nil {
		t.Fatal("hung call returned")
	}
	<-started
	if _, e := b.Get(context.Background()); e == nil {
		t.Fatal("second overlapping hardware call allowed")
	}
	close(release)
}

type fakeBus struct{ failAHT bool }

func (f fakeBus) Tx(addr uint16, w, r []byte) error {
	if addr == 0x38 {
		if f.failAHT {
			return fmt.Errorf("bus error")
		}
		if len(w) > 0 && w[0] == 0x71 {
			r[0] = 8
		}
		if len(w) == 0 && len(r) == 7 {
			copy(r, []byte{8, 0x80, 0, 0x06, 0, 0, 0})
			r[6] = crc8(r[:6])
		}
		return nil
	}
	if len(w) > 0 {
		switch w[0] {
		case 0xD0:
			r[0] = 0x58
		case 0x88:
			copy(r, bmpCalibration())
		case 0xF7:
			copy(r, []byte{0x65, 0x5a, 0xc0, 0x7e, 0xed, 0})
		}
	}
	return nil
}
func bmpCalibration() []byte {
	b := make([]byte, 24)
	vals := []int{27504, 26435, -1000, 36477, -10685, 3024, 2855, 140, -7, 15500, -14600, 6000}
	for i, v := range vals {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(v))
	}
	return b
}
func TestBMPCompensation(t *testing.T) {
	b := []byte{0x65, 0x5a, 0xc0, 0x7e, 0xed, 0}
	p, e := BMPPressure(bmpCalibration(), b)
	if e != nil || math.Abs(p-1006.5327) > 0.01 {
		t.Fatalf("Bosch reference vector: %f %v", p, e)
	}
	if _, e = BMPPressure(make([]byte, 24), b); e == nil {
		t.Fatal("zero calibration accepted")
	}
}
func TestAmbientAndIndependentPressure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		a := Ambient{Bus: fakeBus{failAHT: fail}, AHTAddress: 0x38, BMPAddress: 0x77}
		v := a.Read(context.Background())
		if !v["room_pressure_hpa"].Valid() {
			t.Fatal("pressure blocked by AHT failure")
		}
		if v["room_temperature_c"].Valid() == fail {
			t.Fatal("AHT quality incorrect")
		}
		if !fail && math.Abs(*v["room_humidity_percent"].Value-50) > 0.01 {
			t.Fatal("humidity conversion incorrect")
		}
	}
}

// ahtFaultBus keeps BMP280 accessible while injecting chip-local AHT20 faults.
type ahtFaultBus struct {
	fakeBus
	fault string
}

func (b *ahtFaultBus) Tx(addr uint16, write, read []byte) error {
	if addr == 0x38 && b.fault == "missing" {
		return fmt.Errorf("AHT20 did not acknowledge")
	}
	if err := b.fakeBus.Tx(addr, write, read); err != nil {
		return err
	}
	if addr == 0x38 && len(write) == 0 && len(read) == 7 {
		switch b.fault {
		case "crc":
			read[6] ^= 1
		case "busy":
			read[0] |= 0x80
			read[6] = crc8(read[:6])
		}
	}
	return nil
}

func TestAHT20FaultsPreservePressureAndRecoverWithoutRestart(t *testing.T) {
	for _, fault := range []string{"missing", "crc", "busy"} {
		t.Run(fault, func(t *testing.T) {
			bus := &ahtFaultBus{fault: fault}
			ambient := Ambient{Bus: bus, AHTAddress: 0x38, BMPAddress: 0x77}
			for attempt := 0; attempt < 3; attempt++ {
				readings := ambient.Read(context.Background())
				for _, name := range []string{"room_temperature_c", "room_humidity_percent"} {
					if readings[name].Value != nil || readings[name].Quality != "error" {
						t.Fatalf("%s fault produced a valid %s", fault, name)
					}
				}
				if !readings["room_pressure_hpa"].Valid() {
					t.Fatal("AHT20 fault discarded a valid BMP280 reading")
				}
			}
			bus.fault = ""
			recovered := ambient.Read(context.Background())
			for _, name := range []string{"room_temperature_c", "room_humidity_percent", "room_pressure_hpa"} {
				if !recovered[name].Valid() {
					t.Fatalf("%s did not recover on the existing adapter", name)
				}
			}
			if math.Abs(*recovered["room_humidity_percent"].Value-50) > 0.01 {
				t.Fatal("incorrect recovered humidity")
			}
		})
	}
}
