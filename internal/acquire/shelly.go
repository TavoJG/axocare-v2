package acquire

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/octaviojg/axocare-v2/internal/model"
)

type Shelly struct {
	URL    string
	Client *http.Client
}

func NewShelly(origin string) *Shelly {
	return &Shelly{URL: strings.TrimSuffix(origin, "/"), Client: &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (s *Shelly) get(ctx context.Context, method string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", s.URL+"/rpc/"+method+"?id=0", nil)
	if e != nil {
		return e
	}
	r, e := s.Client.Do(req)
	if e != nil {
		return errors.New("Shelly connection failed")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return errors.New("Shelly rejected status request")
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, 65537))
	if e != nil || len(b) > 65536 {
		return errors.New("Shelly response exceeds limit")
	}
	return json.Unmarshal(b, out)
}
func (s *Shelly) Power(ctx context.Context) map[string]model.Metric {
	out := map[string]model.Metric{}
	for _, n := range model.PowerMetrics {
		out[n] = model.Invalid("unavailable")
	}
	var v struct {
		Power   *float64 `json:"act_power"`
		Current *float64 `json:"current"`
		Voltage *float64 `json:"voltage"`
		Errors  []string `json:"errors"`
	}
	if e := s.get(ctx, "EM1.GetStatus", &v); e != nil {
		for _, n := range []string{"power_w", "current_a", "voltage_v"} {
			out[n] = model.Invalid("error")
		}
		return out
	}
	for n, p := range map[string]*float64{"power_w": v.Power, "current_a": v.Current, "voltage_v": v.Voltage} {
		if p != nil {
			out[n] = model.Check(n, model.Number(*p))
		}
	}
	for _, failure := range v.Errors {
		switch failure {
		case "out_of_range:act_power":
			out["power_w"] = model.Invalid("error")
		case "out_of_range:current":
			out["current_a"] = model.Invalid("error")
		case "out_of_range:voltage":
			out["voltage_v"] = model.Invalid("error")
		default:
			for _, n := range []string{"power_w", "current_a", "voltage_v"} {
				out[n] = model.Invalid("error")
			}
		}
	}
	return out
}
func (s *Shelly) Energy(ctx context.Context) model.Metric {
	var v struct {
		Energy *float64 `json:"total_act_energy"`
		Errors []string `json:"errors"`
	}
	if e := s.get(ctx, "EM1Data.GetStatus", &v); e != nil || len(v.Errors) > 0 {
		return model.Invalid("error")
	}
	if v.Energy == nil {
		return model.Invalid("unavailable")
	}
	return model.Check("energy_total_wh", model.Number(*v.Energy))
}
