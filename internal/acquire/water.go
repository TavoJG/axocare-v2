// Package acquire contains hardware adapters. Adapters never fabricate readings.
package acquire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/octaviojg/axocare-v2/internal/model"
)

type Water struct{ Root, ID string }

func (w Water) Read(ctx context.Context) model.Metric {
	if ctx.Err() != nil {
		return model.Invalid("error")
	}
	b, e := os.ReadFile(filepath.Join(w.Root, w.ID, "w1_slave"))
	if e != nil {
		if os.IsNotExist(e) {
			return model.Invalid("unavailable")
		}
		return model.Invalid("error")
	}
	v, e := ParseWater(string(b))
	if e != nil {
		return model.Invalid("error")
	}
	return model.Number(v)
}
func ParseWater(raw string) (float64, error) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) != 2 || !strings.HasSuffix(strings.TrimSpace(lines[0]), "YES") {
		return 0, errors.New("1-Wire CRC failed")
	}
	i := strings.Index(lines[1], "t=")
	if i < 0 {
		return 0, errors.New("missing 1-Wire temperature")
	}
	n, e := strconv.ParseInt(strings.TrimSpace(lines[1][i+2:]), 10, 32)
	if e != nil {
		return 0, e
	}
	v := float64(n) / 1000
	if v < -55 || v > 125 || v == 85 {
		return 0, fmt.Errorf("invalid or power-on DS18B20 reading")
	}
	return v, nil
}
