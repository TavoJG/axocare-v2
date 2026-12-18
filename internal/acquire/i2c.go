package acquire

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/octaviojg/axocare-v2/internal/model"
)

// Bus serializes all access to the shared physical bus, including conversions.
// Implementations must not start a second transaction while a previous one hangs.
type Bus interface {
	Tx(address uint16, write, read []byte) error
}
type Ambient struct {
	Bus                    Bus
	AHTAddress, BMPAddress uint16
	mu                     sync.Mutex
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
func (a *Ambient) Read(ctx context.Context) map[string]model.Metric {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]model.Metric{"room_temperature_c": model.Invalid("error"), "room_humidity_percent": model.Invalid("error"), "room_pressure_hpa": model.Invalid("error")}
	t, h, e := a.aht(ctx)
	if e == nil {
		out["room_temperature_c"] = model.Number(t)
		out["room_humidity_percent"] = model.Check("room_humidity_percent", model.Number(h))
	}
	if p, e := a.bmp(ctx); e == nil {
		out["room_pressure_hpa"] = model.Check("room_pressure_hpa", model.Number(p))
	}
	return out
}
func (a *Ambient) aht(ctx context.Context) (float64, float64, error) {
	status := make([]byte, 1)
	if e := a.Bus.Tx(a.AHTAddress, []byte{0x71}, status); e != nil {
		return 0, 0, e
	}
	if status[0]&0x08 == 0 {
		if e := a.Bus.Tx(a.AHTAddress, []byte{0xBE, 0x08, 0}, nil); e != nil {
			return 0, 0, e
		}
		if e := sleep(ctx, 10*time.Millisecond); e != nil {
			return 0, 0, e
		}
	}
	if e := a.Bus.Tx(a.AHTAddress, []byte{0xAC, 0x33, 0}, nil); e != nil {
		return 0, 0, e
	}
	if e := sleep(ctx, 85*time.Millisecond); e != nil {
		return 0, 0, e
	}
	b := make([]byte, 7)
	if e := a.Bus.Tx(a.AHTAddress, nil, b); e != nil {
		return 0, 0, e
	}
	if b[0]&0x80 != 0 || b[0]&0x08 == 0 {
		return 0, 0, errors.New("AHT20 busy or uncalibrated")
	}
	if crc8(b[:6]) != b[6] {
		return 0, 0, errors.New("AHT20 CRC mismatch")
	}
	h := float64(uint32(b[1])<<12|uint32(b[2])<<4|uint32(b[3])>>4) * 100 / 1048576
	t := float64(uint32(b[3]&15)<<16|uint32(b[4])<<8|uint32(b[5]))*200/1048576 - 50
	return t, h, nil
}
func crc8(b []byte) byte {
	crc := byte(0xff)
	for _, v := range b {
		crc ^= v
		for i := 0; i < 8; i++ {
			if crc&0x80 != 0 {
				crc = (crc << 1) ^ 0x31
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
func (a *Ambient) bmp(ctx context.Context) (float64, error) {
	id := make([]byte, 1)
	if e := a.Bus.Tx(a.BMPAddress, []byte{0xD0}, id); e != nil {
		return 0, e
	}
	if id[0] != 0x58 {
		return 0, errors.New("unexpected BMP280 chip ID")
	}
	cal := make([]byte, 24)
	if e := a.Bus.Tx(a.BMPAddress, []byte{0x88}, cal); e != nil {
		return 0, e
	}
	if e := a.Bus.Tx(a.BMPAddress, []byte{0xF4, 0x25}, nil); e != nil {
		return 0, e
	}
	if e := sleep(ctx, 15*time.Millisecond); e != nil {
		return 0, e
	}
	status := make([]byte, 1)
	if e := a.Bus.Tx(a.BMPAddress, []byte{0xF3}, status); e != nil {
		return 0, e
	}
	if status[0]&0x09 != 0 {
		return 0, errors.New("BMP280 conversion or calibration busy")
	}
	b := make([]byte, 6)
	if e := a.Bus.Tx(a.BMPAddress, []byte{0xF7}, b); e != nil {
		return 0, e
	}
	return BMPPressure(cal, b)
}

// BMPPressure implements Bosch's floating-point compensation equations, returning hPa.
func BMPPressure(cal, b []byte) (float64, error) {
	if len(cal) != 24 || len(b) != 6 {
		return 0, errors.New("invalid BMP280 register length")
	}
	u := func(i int) float64 { return float64(binary.LittleEndian.Uint16(cal[i : i+2])) }
	s := func(i int) float64 { return float64(int16(binary.LittleEndian.Uint16(cal[i : i+2]))) }
	adcP := float64(uint32(b[0])<<12 | uint32(b[1])<<4 | uint32(b[2])>>4)
	adcT := float64(uint32(b[3])<<12 | uint32(b[4])<<4 | uint32(b[5])>>4)
	if adcP == 524288 || adcT == 524288 {
		return 0, errors.New("BMP280 measurement disabled")
	}
	t1 := (adcT/16384 - u(0)/1024) * s(2)
	t2 := math.Pow(adcT/131072-u(0)/8192, 2) * s(4)
	fine := t1 + t2
	v1 := fine/2 - 64000
	v2 := v1 * v1 * s(16) / 32768
	v2 += v1 * s(14) * 2
	v2 = v2/4 + s(12)*65536
	v1 = (s(10)*v1*v1/524288 + s(8)*v1) / 524288
	v1 = (1 + v1/32768) * u(6)
	if v1 == 0 {
		return 0, errors.New("invalid BMP280 calibration")
	}
	p := 1048576 - adcP
	p = (p - v2/4096) * 6250 / v1
	v1 = s(22) * p * p / 2147483648
	v2 = p * s(20) / 32768
	p += (v1 + v2 + s(18)) / 16
	p /= 100
	if p <= 0 || math.IsNaN(p) || math.IsInf(p, 0) {
		return 0, errors.New("invalid BMP280 pressure")
	}
	return p, nil
}
