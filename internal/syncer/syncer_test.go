package syncer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/octaviojg/axocare-v2/internal/model"
	"github.com/octaviojg/axocare-v2/internal/status"
	"github.com/octaviojg/axocare-v2/internal/store"
)

func setup(t *testing.T, handler http.HandlerFunc) (*Sender, time.Time) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	s, e := store.Open(filepath.Join(t.TempDir(), "pi.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	now := time.Now()
	state := status.New("boot", now)
	state.ObserveClock(now.Add(-time.Second), true)
	state.ObserveClock(now, true)
	return &Sender{Store: s, Status: state, URL: srv.URL, Device: "aquarium-1", Token: "test-secret", Client: srv.Client(), Interval: 30 * time.Second}, now
}
func enqueue(t *testing.T, s *Sender, now time.Time) {
	t.Helper()
	metrics := map[string]model.Metric{}
	for _, n := range model.PowerMetrics {
		metrics[n] = model.Number(10)
	}
	v := model.Sample{ID: model.ID(), Boot: "boot", Kind: "power", Sequence: 1, Observed: &now, Metrics: metrics}
	if e := s.Store.Save(context.Background(), v, now); e != nil {
		t.Fatal(e)
	}
}
func TestTLSUploadAndImmutableLostAck(t *testing.T) {
	var first []byte
	attempts := 0
	s, now := setup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Error("credential header missing")
		}
		raw, _ := io.ReadAll(r.Body)
		attempts++
		if attempts == 1 {
			first = raw
			w.WriteHeader(503)
			return
		}
		if string(raw) != string(first) {
			t.Error("retry changed batch bytes")
		}
		var b model.Batch
		json.Unmarshal(raw, &b)
		json.NewEncoder(w).Encode(model.Ack{ID: b.ID, IDs: b.IDs(), ServerTime: time.Now().UTC(), Duplicates: len(b.IDs())})
	})
	ctx := context.Background()
	enqueue(t, s, now)
	b, durable, e := s.Prepare(ctx, "live", now)
	if e != nil || !durable {
		t.Fatal(e)
	}
	if next, e := s.Deliver(ctx, *b, true, now); e == nil || !next.After(now) {
		t.Fatal("503 did not retry")
	}
	pending, e := s.Store.Pending(ctx, "live", now.Add(time.Minute))
	if e != nil || pending == nil {
		t.Fatal("retry not durable")
	}
	if _, e = s.Deliver(ctx, *pending, true, now.Add(time.Minute)); e != nil {
		t.Fatal(e)
	}
	stats, _ := s.Store.Stats(ctx)
	if stats.Count != 0 {
		t.Fatal("accepted batch stayed queued")
	}
}
func TestAuthThrottleQuarantineAndMalformedAck(t *testing.T) {
	for _, code := range []int{401, 403, 429, 409, 422, 200} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			s, now := setup(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(code)
				io.WriteString(w, `{"batch_id":"wrong"}`)
			})
			ctx := context.Background()
			enqueue(t, s, now)
			b, _, _ := s.Prepare(ctx, "live", now)
			next, e := s.Deliver(ctx, *b, true, now)
			stats, _ := s.Store.Stats(ctx)
			if stats.Count != 1 {
				t.Fatal("rejection lost sample")
			}
			switch code {
			case 401, 403:
				if !s.Status.Snapshot(now).Suspended {
					t.Fatal("bad credential did not suspend")
				}
			case 429:
				if next.Before(now.Add(120 * time.Second)) {
					t.Fatal("Retry-After ignored")
				}
			case 409, 422:
				if p, _ := s.Store.Pending(ctx, "live", now.Add(time.Hour)); p != nil {
					t.Fatal("permanent error retried")
				}
			case 200:
				if e == nil || next.IsZero() {
					t.Fatal("malformed ACK accepted")
				}
			}
		})
	}
}
func TestRetentionExpiryAndHealthOnly(t *testing.T) {
	s, now := setup(t, func(w http.ResponseWriter, r *http.Request) {
		var b model.Batch
		json.NewDecoder(r.Body).Decode(&b)
		if len(b.IDs()) > 0 {
			w.WriteHeader(422)
			json.NewEncoder(w).Encode(model.APIError{Code: "retention_expired", Rejected: b.IDs()})
			return
		}
		if b.Health.Storage {
			t.Error("storage failure concealed")
		}
		json.NewEncoder(w).Encode(model.Ack{ID: b.ID, IDs: []string{}, ServerTime: time.Now().UTC()})
	})
	ctx := context.Background()
	enqueue(t, s, now)
	b, _, _ := s.Prepare(ctx, "live", now)
	if _, e := s.Deliver(ctx, *b, true, now); e != nil {
		t.Fatal(e)
	}
	stats, _ := s.Store.Stats(ctx)
	if stats.Count != 0 || stats.Lost != 1 {
		t.Fatal("expiry not accounted")
	}
	s.Store.Close()
	b, durable, e := s.Prepare(ctx, "live", now)
	if e != nil || durable {
		t.Fatal("health fallback unavailable")
	}
	if _, e = s.Deliver(ctx, *b, false, now); e != nil {
		t.Fatal(e)
	}
}
func TestRetryAfterAndBackoffBounds(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, raw := range []string{"120", now.Add(120 * time.Second).Format(http.TimeFormat)} {
		if !retryAfter(raw, now).Equal(now.Add(120 * time.Second)) {
			t.Fatal("Retry-After parse")
		}
	}
	for i := 0; i < 100; i++ {
		d := backoff(i)
		if d < time.Second || d > 5*time.Minute {
			t.Fatalf("backoff outside bound: %v", d)
		}
	}
}

func TestWorkerPrioritizesFreshHealthBeforeRestoredBacklog(t *testing.T) {
	reports := make(chan model.Batch, 8)
	s, now := setup(t, func(w http.ResponseWriter, r *http.Request) {
		var b model.Batch
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
			t.Error(e)
			w.WriteHeader(400)
			return
		}
		reports <- b
		json.NewEncoder(w).Encode(model.Ack{ID: b.ID, IDs: b.IDs(), ServerTime: time.Now().UTC()})
	})
	old := now.Add(-time.Minute)
	enqueue(t, s, old)
	pending, _, e := s.Prepare(context.Background(), "live", old)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2800*time.Millisecond)
	defer cancel()
	s.Run(ctx)
	select {
	case first := <-reports:
		if first.ID == pending.ID || first.Mode != "live" || first.Sent == nil || first.Sent.Before(now) {
			t.Fatal("restored backlog sent before newly generated live health")
		}
	default:
		t.Fatal("fresh report not sent")
	}
	select {
	case second := <-reports:
		if second.ID != pending.ID {
			t.Fatal("immutable backlog not retried after fresh report")
		}
	default:
		t.Fatal("backlog not drained")
	}
}
