package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
)

func TestLocalSavePreservesRemoteQueueAndHistory(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	save(t, s, sample(1, now), now)
	if err := s.SaveWithQueue(ctx, sample(2, now.Add(time.Second)), now, false); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Stats(ctx)
	if st.Count != 1 {
		t.Fatalf("local save changed existing queue: %+v", st)
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("history missing: %d %v", count, err)
	}
	// Local-only maintenance does not silently discard an older queued record.
	_, err := s.Maintain(ctx, "/tmp", Budgets{PreserveQueue: true, Retention: time.Second, QueueBytes: 1 << 30, DatabaseBytes: 8 << 30, ReserveBytes: 0}, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	st, _ = s.Stats(ctx)
	if st.Count != 1 || st.Lost != 0 {
		t.Fatal("maintenance altered preserved remote queue")
	}
}
func TestAggregatesRetentionWeightsGapsAndEnergyReset(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Hour)
	for i, value := range []float64{10, 20, 30} {
		v := sample(int64(i+1), now.Add(time.Duration(i)*10*time.Second))
		v.Metrics["power_w"] = model.Number(value)
		if err := s.SaveWithQueue(ctx, v, now, false); err != nil {
			t.Fatal(err)
		}
	}
	points, err := s.Aggregate(ctx, "power_w", "1m", now, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 || points[0].Value == nil || *points[0].Value != 20 || points[0].Count != 3 || points[0].Coverage != .25 || *points[0].Min != 10 || *points[0].Max != 30 || points[1].Value != nil {
		t.Fatalf("aggregate wrong: %+v", points)
	}
	for i, value := range []float64{100, 110, 2, 7} {
		v := sample(int64(i+4), now.Add(time.Duration(i+2)*time.Minute))
		v.EnergyAttempt = true
		v.Metrics["energy_total_wh"] = model.Number(value)
		if err := s.SaveWithQueue(ctx, v, now, false); err != nil {
			t.Fatal(err)
		}
	}
	energy, err := s.Aggregate(ctx, "energy_delta_wh", "15m", now, now.Add(15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	// The first counter 100 is separated from earlier evidence by >90s. Reset 110 -> 2 contributes no delta.
	if len(energy) != 1 || energy[0].Value == nil || *energy[0].Value != 15 {
		t.Fatalf("energy bridged a gap/reset: %+v", energy)
	}
	// Summaries survive removal of raw history.
	if _, err = s.db.Exec(`DELETE FROM samples`); err != nil {
		t.Fatal(err)
	}
	points, err = s.Aggregate(ctx, "power_w", "1m", now, now.Add(time.Minute))
	if err != nil || len(points) != 1 || points[0].Value == nil {
		t.Fatal("summary depended on retained raw data")
	}
}
func TestResolutionAndOnlineBackup(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		span time.Duration
		want string
	}{{time.Hour, "raw"}, {24 * time.Hour, "1m"}, {7 * 24 * time.Hour, "15m"}, {30 * 24 * time.Hour, "1h"}, {365 * 24 * time.Hour, "1d"}} {
		got, err := HistoryResolution("auto", now.Add(-tc.span), now, now)
		if err != nil || got != tc.want {
			t.Fatalf("resolution %s: %s %v", tc.span, got, err)
		}
	}
	if _, err := HistoryResolution("raw", now.Add(-3*time.Hour), now, now); err == nil {
		t.Fatal("unbounded raw query")
	}
	s := database(t)
	save(t, s, sample(1, now), now)
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := s.Backup(context.Background(), dest); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(context.Background(), dest); err == nil {
		t.Fatal("overwrote backup")
	}
	info, _ := os.Stat(dest)
	if info.Mode().Perm() != 0600 {
		t.Fatal("backup is not private")
	}
	copy, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	st, err := copy.Stats(context.Background())
	if err != nil || st.Count != 1 {
		t.Fatal("committed WAL records missing from backup")
	}
}

func TestV1UpgradeBackfillsWithoutChangingQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Minute)
	save(t, s, sample(1, now), now)
	// Reconstruct the exact pre-upgrade store: v1 tables and its original checksum.
	for _, name := range []string{"summaries", "energy_intervals", "alert_state", "notifications", "incidents", "camera_usage"} {
		if _, err = s.db.Exec(`DROP TABLE ` + name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.db.Exec(`DELETE FROM schema_migrations WHERE version=2`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stats, err := s.Stats(context.Background())
	if err != nil || stats.Count != 1 {
		t.Fatal("upgrade lost queue")
	}
	points, err := s.Aggregate(context.Background(), "power_w", "1m", now, now.Add(time.Minute))
	if err != nil || len(points) != 1 || points[0].Value == nil || *points[0].Value != 10 {
		t.Fatalf("upgrade failed backfill: %+v %v", points, err)
	}
}
func TestEnergyIntervalsAreNotInventedAcrossMinuteBoundaries(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Hour)
	for i, value := range []float64{100, 110} {
		v := sample(int64(i+1), at.Add(40*time.Second+time.Duration(i)*time.Minute))
		v.EnergyAttempt = true
		v.Metrics["energy_total_wh"] = model.Number(value)
		if err := s.SaveWithQueue(ctx, v, at, false); err != nil {
			t.Fatal(err)
		}
	}
	minute, err := s.Aggregate(ctx, "energy_delta_wh", "1m", at, at.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range minute {
		if p.Value != nil {
			t.Fatal("cross-minute interval was assigned to an invented minute")
		}
	}
	longer, err := s.Aggregate(ctx, "energy_delta_wh", "15m", at, at.Add(15*time.Minute))
	if err != nil || len(longer) != 1 || longer[0].Value == nil || *longer[0].Value != 10 {
		t.Fatalf("whole interval total lost: %+v %v", longer, err)
	}
}
