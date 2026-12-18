package store

import (
	"context"
	"errors"
	"time"

	"github.com/octaviojg/axocare-v2/internal/model"
)

func (s *Store) Smoke(ctx context.Context) error {
	now := time.Now().UTC()
	metrics := map[string]model.Metric{}
	for _, n := range model.PowerMetrics {
		metrics[n] = model.Number(1)
	}
	sample := model.Sample{ID: model.ID(), Boot: model.ID(), Kind: "power", Observed: &now, Metrics: metrics}
	if e := s.Save(ctx, sample, now); e != nil {
		return e
	}
	v, e := s.Latest(ctx, "power_w", true)
	if e != nil {
		return e
	}
	if !v.Metric.Valid() || *v.Metric.Value != 1 {
		return errors.New("SQLite smoke read mismatch")
	}
	stats, e := s.Stats(ctx)
	if e != nil {
		return e
	}
	if stats.Count != 1 {
		return errors.New("SQLite smoke queue mismatch")
	}
	return s.Integrity(ctx)
}
