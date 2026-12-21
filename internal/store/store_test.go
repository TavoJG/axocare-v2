package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
)

func database(t *testing.T) *Store {
	t.Helper()
	s, e := Open(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func sample(n int64, now time.Time) model.Sample {
	m := map[string]model.Metric{}
	for _, name := range model.PowerMetrics {
		m[name] = model.Number(10)
	}
	return model.Sample{ID: model.ID(), Boot: "boot", Kind: "power", Sequence: n, Observed: &now, Uptime: n * 5000, Metrics: m}
}
func save(t *testing.T, s *Store, v model.Sample, now time.Time) {
	t.Helper()
	if e := s.Save(context.Background(), v, now); e != nil {
		t.Fatal(e)
	}
}
func batch(t *testing.T, s *Store, now time.Time) *StoredBatch {
	t.Helper()
	b, e := s.CreateBatch(context.Background(), "aquarium-1", "live", now, &now, model.Health{Storage: true})
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestAtomicPersistenceAndAck(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	v := sample(1, now)
	save(t, s, v, now)
	if e := s.Save(ctx, v, now); e == nil {
		t.Fatal("duplicate sample accepted")
	}
	stats, e := s.Stats(ctx)
	if e != nil || stats.Count != 1 {
		t.Fatalf("stats: %+v %v", stats, e)
	}
	b := batch(t, s, now)
	var wire model.Batch
	if e = json.Unmarshal(b.Payload, &wire); e != nil {
		t.Fatal(e)
	}
	if len(wire.Power) != 1 || wire.Power[0].ID != v.ID {
		t.Fatal("sample missing from batch")
	}
	bad := model.Ack{ID: b.ID, IDs: []string{model.ID()}, ServerTime: now}
	if s.Ack(ctx, *b, bad) == nil {
		t.Fatal("foreign accepted ID")
	}
	good := model.Ack{ID: b.ID, IDs: wire.IDs(), ServerTime: now}
	if e = s.Ack(ctx, *b, good); e != nil {
		t.Fatal(e)
	}
	stats, _ = s.Stats(ctx)
	if stats.Count != 0 {
		t.Fatal("ACK did not clear queue")
	}
	last, e := s.Latest(ctx, "power_w", true)
	if e != nil || !last.Metric.Valid() {
		t.Fatal("ACK removed history")
	}
}
func TestQueueRollbackOnFailure(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	_, e := s.db.Exec(`CREATE TRIGGER fail_queue BEFORE INSERT ON outbound BEGIN SELECT RAISE(ABORT,'injected disk failure'); END`)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Save(ctx, sample(1, time.Now()), time.Now()); e == nil {
		t.Fatal("injected write succeeded")
	}
	var count int
	if e = s.db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&count); e != nil || count != 0 {
		t.Fatalf("partial commit: %d %v", count, e)
	}
}
func TestRestartPreservesImmutableBatch(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pi.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	save(t, s, sample(1, now), now)
	b := batch(t, s, now)
	if e = s.Retry(ctx, b.ID, now.Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	pending, e := s.Pending(ctx, "live", now)
	if e != nil || pending != nil {
		t.Fatal("retry deadline ignored")
	}
	pending, e = s.Pending(ctx, "live", now.Add(2*time.Second))
	if e != nil || pending.ID != b.ID || string(pending.Payload) != string(b.Payload) || pending.Attempts != 1 {
		t.Fatalf("batch changed: %+v %v", pending, e)
	}
}
func TestNewerOrModifiedSchemaRejected(t *testing.T) {
	for _, statement := range []string{`UPDATE schema_migrations SET version=99 WHERE version=2`, `UPDATE schema_migrations SET checksum='wrong'`} {
		t.Run(statement, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pi.db")
			s, e := Open(path)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = s.db.Exec(statement); e != nil {
				t.Fatal(e)
			}
			s.Close()
			if reopened, e := Open(path); e == nil {
				reopened.Close()
				t.Fatal("unsupported database accepted")
			}
		})
	}
}
func TestExpireAndQuarantine(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	a, c := sample(1, now), sample(2, now)
	save(t, s, a, now)
	save(t, s, c, now)
	b := batch(t, s, now)
	if e := s.Expire(ctx, *b, []string{model.ID()}, now); e == nil {
		t.Fatal("foreign rejection accepted")
	}
	if e := s.Expire(ctx, *b, []string{a.ID}, now); e != nil {
		t.Fatal(e)
	}
	stats, _ := s.Stats(ctx)
	if stats.Count != 1 || stats.Lost != 1 {
		t.Fatalf("loss accounting: %+v", stats)
	}
	replacement := batch(t, s, now)
	if replacement.ID == b.ID {
		t.Fatal("rebatch reused ID")
	}
	var wire model.Batch
	json.Unmarshal(replacement.Payload, &wire)
	if len(wire.IDs()) != 1 || wire.IDs()[0] != c.ID {
		t.Fatal("valid remainder lost")
	}
	if e := s.Quarantine(ctx, replacement.ID); e != nil {
		t.Fatal(e)
	}
	pending, e := s.Pending(ctx, "live", now)
	if e != nil || pending != nil {
		t.Fatal("quarantine retried")
	}
	fresh := sample(3, now)
	save(t, s, fresh, now)
	var live model.Batch
	json.Unmarshal(batch(t, s, now).Payload, &live)
	if len(live.IDs()) != 1 || live.IDs()[0] != fresh.ID {
		t.Fatal("quarantine blocked live")
	}
}
func TestLiveFirstSelectionAndWireLimits(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for n := int64(1); n <= 510; n++ {
		when := now.Add(-time.Hour)
		if n == 510 {
			when = now
		}
		save(t, s, sample(n, when), when)
	}
	b := batch(t, s, now)
	var wire model.Batch
	json.Unmarshal(b.Payload, &wire)
	if len(wire.IDs()) != 1 || wire.Power[0].Sequence != 510 {
		t.Fatal("old records entered live batch")
	}
	replay, e := s.CreateBatch(ctx, "aquarium-1", "replay", now, &now, model.Health{})
	if e != nil {
		t.Fatal(e)
	}
	json.Unmarshal(replay.Payload, &wire)
	if len(wire.IDs()) > 500 || len(replay.Payload) > 262144 {
		t.Fatal("wire limits exceeded")
	}
}
func TestEnergyEpochsAndGaps(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	vals := []float64{100, 110, 5, 10, 20}
	offsets := []time.Duration{0, time.Minute, 2 * time.Minute, 3 * time.Minute, 6 * time.Minute}
	for i, val := range vals {
		when := now.Add(offsets[i])
		v := sample(int64(i+1), when)
		v.Metrics["energy_total_wh"] = model.Number(val)
		save(t, s, v, when)
	}
	points, e := s.History(ctx, "energy_delta_wh", now, now.Add(7*time.Minute))
	if e != nil {
		t.Fatal(e)
	}
	if len(points) != 5 || points[0].Value != nil || points[1].Value == nil || *points[1].Value != 10 || points[2].Value != nil || *points[3].Value != 5 || points[4].Value != nil {
		t.Fatalf("incorrect energy deltas: %+v", points)
	}
}
func TestPruningAccountsLossAndPreservesValidMembers(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-31 * 24 * time.Hour)
	a, b := sample(1, old), sample(2, now)
	save(t, s, a, old)
	save(t, s, b, now)
	_, e := s.CreateBatch(ctx, "aquarium-1", "replay", now, &now, model.Health{})
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.Maintain(ctx, sPath(t, s), Budgets{Retention: 30 * 24 * time.Hour, QueueBytes: 2 << 30, DatabaseBytes: 8 << 30}, now)
	if e != nil {
		t.Fatalf("maintenance: %v %+v", e, p)
	}
	stats, _ := s.Stats(ctx)
	if stats.Count != 1 || stats.Lost != 1 {
		t.Fatalf("pruning: %+v", stats)
	}
	last, _ := s.Latest(ctx, "power_w", true)
	if last.Uptime != b.Uptime {
		t.Fatal("newest sample was pruned")
	}
}
func sPath(t *testing.T, s *Store) string {
	t.Helper()
	var seq int
	var name, path string
	if e := s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); e != nil {
		t.Fatal(e)
	}
	return path
}
func TestUnknownClockExcludedAndFailuresPreserved(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	a := sample(1, now)
	a.Observed = nil
	save(t, s, a, now)
	b := sample(2, now)
	b.Metrics["power_w"] = model.Invalid("error")
	save(t, s, b, now)
	p, e := s.History(ctx, "power_w", now.Add(-time.Minute), now.Add(time.Minute))
	if e != nil || len(p) != 1 || p[0].Value != nil || p[0].Coverage != 0 {
		t.Fatalf("unknown/invalid handling: %+v %v", p, e)
	}
	last, _ := s.Latest(ctx, "power_w", true)
	attempt, _ := s.Latest(ctx, "power_w", false)
	if !last.Metric.Valid() || attempt.Metric.Quality != "error" {
		t.Fatal("last good and latest attempt conflated")
	}
}

func TestEnergyNotScheduledDoesNotInvalidateLastAttempt(t *testing.T) {
	s := database(t)
	now := time.Now().UTC()
	first := sample(1, now)
	save(t, s, first, now)
	unscheduled := sample(2, now.Add(5*time.Second))
	unscheduled.Metrics["energy_total_wh"] = model.Invalid("unavailable")
	save(t, s, unscheduled, now.Add(5*time.Second))
	last, e := s.Latest(context.Background(), "energy_total_wh", false)
	if e != nil || !last.Metric.Valid() || last.Uptime != first.Uptime {
		t.Fatal("unscheduled counter invalidated last attempt")
	}
	failed := sample(3, now.Add(time.Minute))
	failed.EnergyAttempt = true
	failed.Metrics["energy_total_wh"] = model.Invalid("unavailable")
	save(t, s, failed, now.Add(time.Minute))
	last, e = s.Latest(context.Background(), "energy_total_wh", false)
	if e != nil || last.Metric.Valid() {
		t.Fatal("real failed energy attempt concealed")
	}
}

func TestSQLitePragmas(t *testing.T) {
	s := database(t)
	for pragma, want := range map[string]string{"journal_mode": "wal", "synchronous": "2", "foreign_keys": "1", "busy_timeout": "5000", "auto_vacuum": "2"} {
		var got string
		if e := s.db.QueryRow("PRAGMA " + pragma).Scan(&got); e != nil || got != want {
			t.Fatalf("%s: %s != %s (%v)", pragma, got, want, e)
		}
	}
}
func TestQueueBudgetDropsOnlyNecessaryOldestRecords(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for n := int64(1); n <= 3; n++ {
		save(t, s, sample(n, now), now)
	}
	before, _ := s.Stats(ctx)
	_, e := s.Maintain(ctx, sPath(t, s), Budgets{Retention: time.Hour, QueueBytes: before.Bytes - 1, DatabaseBytes: 8 << 30}, now)
	if e != nil {
		t.Fatal(e)
	}
	after, _ := s.Stats(ctx)
	if after.Count != 2 || after.Lost != 1 {
		t.Fatalf("over-pruned queue: %+v", after)
	}
}

func TestDatabaseIdentityBinding(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	if e := s.BindDevice(ctx, "aquarium-1"); e != nil {
		t.Fatal(e)
	}
	if e := s.BindDevice(ctx, "aquarium-1"); e != nil {
		t.Fatal(e)
	}
	if e := s.BindDevice(ctx, "aquarium-2"); e == nil {
		t.Fatal("database changed identity")
	}
	now := time.Now()
	if _, e := s.CreateBatch(ctx, "aquarium-2", "live", now, &now, model.Health{}); e == nil {
		t.Fatal("foreign identity batch created")
	}
}

func TestHistoryNanosecondBoundaries(t *testing.T) {
	s := database(t)
	now := time.Now().UTC().Truncate(time.Second)
	when := now.Add(100 * time.Nanosecond)
	save(t, s, sample(1, when), when)
	points, e := s.History(context.Background(), "power_w", now, when.Add(time.Nanosecond))
	if e != nil || len(points) != 1 || !points[0].Time.Equal(when) {
		t.Fatalf("submillisecond point lost: %+v %v", points, e)
	}
	points, e = s.History(context.Background(), "power_w", now, when)
	if e != nil || len(points) != 0 {
		t.Fatal("exclusive upper bound included its point")
	}
}
func TestDiskPressurePrunesAcknowledgedBeforeQueued(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	older := sample(1, now)
	save(t, s, older, now)
	newer := sample(2, now.Add(time.Second))
	save(t, s, newer, now.Add(time.Second))
	if _, e := s.db.Exec(`DELETE FROM outbound WHERE sample_id=?`, newer.ID); e != nil {
		t.Fatal(e)
	}
	_, e := s.Maintain(ctx, sPath(t, s), Budgets{Retention: time.Hour, QueueBytes: 2 << 30, DatabaseBytes: 1}, now)
	if e != nil {
		t.Fatal(e)
	}
	st, _ := s.Stats(ctx)
	if st.Count != 1 || st.Lost != 0 {
		t.Fatalf("queued data shed before acknowledged history: %+v", st)
	}
}
