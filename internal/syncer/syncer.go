// Package syncer sends immutable telemetry and prioritizes live health over replay.
package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/octaviojg/axocare-v2/internal/model"
	"github.com/octaviojg/axocare-v2/internal/status"
	"github.com/octaviojg/axocare-v2/internal/store"
)

type Sender struct {
	Store              *store.Store
	Status             *status.State
	URL, Device, Token string
	Interval           time.Duration
	Client             *http.Client
	Log                *slog.Logger
}
type Result struct {
	Retry           time.Time
	Permanent, Auth bool
	Expired         []string
	Ack             *model.Ack
}

func Client() *http.Client {
	return &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func (s *Sender) Send(ctx context.Context, b store.StoredBatch, now time.Time) (Result, error) {
	req, e := http.NewRequestWithContext(ctx, "POST", s.URL, bytes.NewReader(b.Payload))
	if e != nil {
		return Result{}, errors.New("invalid telemetry endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	r, e := s.Client.Do(req.WithContext(ctx))
	if e != nil {
		return Result{}, errors.New("telemetry transport failed")
	}
	defer r.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(r.Body, 262145))
	if e != nil || len(raw) > 262144 {
		return Result{}, errors.New("invalid telemetry response size")
	}
	switch {
	case r.StatusCode == 200:
		var ack model.Ack
		if e = json.Unmarshal(raw, &ack); e != nil {
			return Result{}, errors.New("invalid telemetry acknowledgement")
		}
		return Result{Ack: &ack}, nil
	case r.StatusCode == 401 || r.StatusCode == 403:
		return Result{Auth: true}, nil
	case r.StatusCode == 429:
		return Result{Retry: retryAfter(r.Header.Get("Retry-After"), now)}, nil
	case r.StatusCode == 422:
		var api model.APIError
		if json.Unmarshal(raw, &api) == nil && api.Code == "retention_expired" && len(api.Rejected) > 0 {
			return Result{Expired: api.Rejected}, nil
		}
		return Result{Permanent: true}, nil
	case r.StatusCode >= 400 && r.StatusCode < 500:
		return Result{Permanent: true}, nil
	default:
		return Result{}, errors.New("telemetry service unavailable")
	}
}
func retryAfter(value string, now time.Time) time.Time {
	if n, e := strconv.ParseInt(value, 10, 32); e == nil && n >= 0 {
		return now.Add(time.Duration(n) * time.Second)
	}
	if t, e := http.ParseTime(value); e == nil && t.After(now) {
		return t
	}
	return now.Add(time.Minute)
}
func backoff(attempt int) time.Duration {
	if attempt > 8 {
		attempt = 8
	}
	max := 2 * time.Second * time.Duration(1<<attempt)
	if max > 5*time.Minute {
		max = 5 * time.Minute
	}
	return max/2 + time.Duration(rand.Int64N(int64(max/2)+1))
}
func (s *Sender) Prepare(ctx context.Context, mode string, now time.Time) (*store.StoredBatch, bool, error) {
	dbctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if stats, e := s.Store.Stats(dbctx); e == nil {
		s.Status.Stats(stats)
	} else {
		s.Status.Storage(false)
	}
	snap := s.Status.Snapshot(now)
	var sent *time.Time
	if snap.Health.Clock {
		t := now.UTC()
		sent = &t
	}
	b, e := s.Store.CreateBatch(dbctx, s.Device, mode, now, sent, snap.Health)
	if e == nil {
		return b, true, nil
	}
	s.Status.Storage(false)
	if mode != "live" {
		return nil, false, e
	}
	// Storage failure must still be observable. These reports contain no samples
	// and cannot claim any unpersisted acquisition has been synchronized.
	snap = s.Status.Snapshot(now)
	wire := model.Batch{Version: 1, ID: model.ID(), Device: s.Device, Mode: "live", Sent: sent, Health: snap.Health, Sensors: []model.Sample{}, Power: []model.Sample{}}
	raw, e := json.Marshal(wire)
	return &store.StoredBatch{ID: wire.ID, Mode: "live", Payload: raw}, false, e
}
func (s *Sender) Deliver(ctx context.Context, b store.StoredBatch, durable bool, now time.Time) (time.Time, error) {
	result, e := s.Send(ctx, b, now)
	if e == nil && result.Auth {
		s.Status.Suspend()
		if s.Log != nil {
			s.Log.Error("telemetry authentication rejected; restart after correcting credentials")
		}
		return time.Time{}, nil
	}
	if e == nil && result.Ack != nil {
		if durable {
			e = s.Store.Ack(ctx, b, *result.Ack)
		} else {
			e = validateHealthAck(b, *result.Ack)
		}
		if e == nil {
			return time.Time{}, nil
		}
	}
	if e == nil && result.Permanent {
		if durable {
			e = s.Store.Quarantine(ctx, b.ID)
		}
		if s.Log != nil {
			s.Log.Error("telemetry batch quarantined", "batch_id", b.ID)
		}
		return time.Time{}, e
	}
	if e == nil && len(result.Expired) > 0 {
		if durable {
			e = s.Store.Expire(ctx, b, result.Expired, now)
		}
		return time.Time{}, e
	}
	next := result.Retry
	if next.IsZero() {
		next = now.Add(backoff(b.Attempts))
	}
	if durable {
		if retryErr := s.Store.Retry(ctx, b.ID, next); retryErr != nil {
			return next, retryErr
		}
	}
	return next, e
}
func validateHealthAck(b store.StoredBatch, a model.Ack) error {
	if a.ID != b.ID || a.ServerTime.IsZero() || len(a.IDs) != 0 || a.Duplicates != 0 {
		return errors.New("invalid health-only acknowledgement")
	}
	return nil
}
func (s *Sender) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	nextLive := time.Time{}
	nextReplay := time.Time{}
	blocked := time.Time{}
	failures := 0
	replayAllowed := false
	requests := []time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if s.Status.Snapshot(now).Suspended || now.Before(blocked) {
				continue
			}
			for len(requests) > 0 && now.Sub(requests[0]) >= time.Minute {
				requests = requests[1:]
			}
			if len(requests) >= 12 {
				continue
			}
			opctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			var b *store.StoredBatch
			var e error
			durable := true
			if !now.Before(nextLive) {
				b, durable, e = s.Prepare(opctx, "live", now)
				nextLive = now.Add(s.Interval)
			} else if replayAllowed && !now.Before(nextReplay) {
				b, e = s.Store.Pending(opctx, "live", now)
				if e == nil && b == nil {
					b, e = s.Store.Pending(opctx, "replay", now)
				}
				if e == nil && b == nil {
					b, durable, e = s.Prepare(opctx, "replay", now)
				}
				nextReplay = now.Add(15 * time.Second)
			}
			if e == nil && b != nil {
				requests = append(requests, now)
				var retry time.Time
				retry, e = s.Deliver(opctx, *b, durable, now)
				if !retry.IsZero() {
					failures++
					delay := now.Add(backoff(failures - 1))
					if retry.After(delay) {
						delay = retry
					}
					blocked = delay
					replayAllowed = false
				} else {
					failures = 0
					if b.Mode == "live" {
						replayAllowed = true
					}
				}
			}
			cancel()
			if e != nil && s.Log != nil {
				s.Log.Warn("telemetry operation failed", "error", e.Error())
			}
		}
	}
}
