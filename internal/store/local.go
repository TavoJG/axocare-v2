package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
)

const localSchema = `
CREATE TABLE summaries (
 metric TEXT NOT NULL, bucket INTEGER NOT NULL, total REAL NOT NULL DEFAULT 0,
 minimum REAL, maximum REAL, count INTEGER NOT NULL DEFAULT 0,
 expected INTEGER NOT NULL, PRIMARY KEY(metric,bucket)
);
CREATE TABLE alert_state (id INTEGER PRIMARY KEY CHECK(id=1), payload BLOB NOT NULL);
CREATE TABLE incidents (
 id TEXT PRIMARY KEY, rule TEXT NOT NULL, state TEXT NOT NULL,
 priority TEXT NOT NULL, opened_at TEXT NOT NULL, resolved_at TEXT,
 updated INTEGER NOT NULL, notified INTEGER NOT NULL DEFAULT 0, last_accepted INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX incident_updated ON incidents(updated DESC);
CREATE TABLE notifications (
 id TEXT PRIMARY KEY, incident TEXT NOT NULL REFERENCES incidents(id),
 kind TEXT NOT NULL, message TEXT NOT NULL, priority INTEGER NOT NULL,
 attempts INTEGER NOT NULL DEFAULT 0, next_attempt INTEGER NOT NULL,
 accepted INTEGER, UNIQUE(incident,kind)
);
CREATE INDEX notification_due ON notifications(accepted,next_attempt);
CREATE TABLE camera_usage (month TEXT PRIMARY KEY, bytes INTEGER NOT NULL);
CREATE TABLE energy_intervals(id TEXT PRIMARY KEY,start INTEGER NOT NULL,end INTEGER NOT NULL,value REAL NOT NULL);
CREATE INDEX energy_interval_end ON energy_intervals(end);
INSERT INTO summaries(metric,bucket,total,minimum,maximum,count,expected)
 SELECT m.name, CAST(s.observed/60000000000 AS INTEGER)*60,
 COALESCE(SUM(CASE WHEN m.quality='ok' THEN m.value END),0),
 MIN(CASE WHEN m.quality='ok' THEN m.value END), MAX(CASE WHEN m.quality='ok' THEN m.value END),
 COUNT(CASE WHEN m.quality='ok' THEN m.value END),
 CASE WHEN s.kind='sensor' THEN 6 WHEN m.name='energy_total_wh' THEN 1 ELSE 12 END
 FROM metrics m JOIN samples s ON s.id=m.sample_id
 WHERE s.observed IS NOT NULL AND m.attempted=1
 GROUP BY m.name,CAST(s.observed/60000000000 AS INTEGER);
INSERT INTO energy_intervals(id,start,end,value)
 SELECT id,previous_time,observed,value-previous_value FROM (
 SELECT s.id,s.observed,s.epoch,m.value,
 LAG(s.epoch) OVER (ORDER BY s.observed,s.sequence) previous_epoch,
 LAG(s.observed) OVER (ORDER BY s.observed,s.sequence) previous_time,
 LAG(m.value) OVER (ORDER BY s.observed,s.sequence) previous_value
 FROM metrics m JOIN samples s ON s.id=m.sample_id
 WHERE m.name='energy_total_wh' AND m.quality='ok' AND s.observed IS NOT NULL
 ) WHERE epoch=previous_epoch AND observed-previous_time BETWEEN 1 AND 90000000000 AND value>=previous_value;
`

// Database is shared only by internal transactional repositories (alerts and media budgets).
func (s *Store) Database() *sql.DB { return s.db }

func summaryMetric(ctx context.Context, tx *sql.Tx, name string, bucket int64, value *float64, expected int) error {
	count, total := 0, 0.0
	if value != nil {
		count = 1
		total = *value
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO summaries(metric,bucket,total,minimum,maximum,count,expected) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(metric,bucket) DO UPDATE SET total=total+excluded.total,
 minimum=CASE WHEN minimum IS NULL THEN excluded.minimum WHEN excluded.minimum IS NULL THEN minimum ELSE MIN(minimum,excluded.minimum) END,
 maximum=CASE WHEN maximum IS NULL THEN excluded.maximum WHEN excluded.maximum IS NULL THEN maximum ELSE MAX(maximum,excluded.maximum) END,
 count=count+excluded.count`, name, bucket, total, value, value, count, expected)
	return err
}
func addSummaries(ctx context.Context, tx *sql.Tx, v model.Sample, epoch int64) error {
	if v.Observed == nil {
		return nil
	}
	bucket := v.Observed.Unix() / 60 * 60
	for name, m := range v.Metrics {
		expected := 12
		if v.Kind == "sensor" {
			expected = 6
		}
		if name == "energy_total_wh" {
			if !v.EnergyAttempt && m.Quality == "unavailable" {
				continue
			}
			expected = 1
		}
		value := m.Value
		if !m.Valid() {
			value = nil
		}
		if err := summaryMetric(ctx, tx, name, bucket, value, expected); err != nil {
			return err
		}
	}
	if v.Kind != "power" || (!v.EnergyAttempt && v.Metrics["energy_total_wh"].Quality == "unavailable") {
		return nil
	}
	var delta *float64
	var intervalStart int64
	m := v.Metrics["energy_total_wh"]
	if m.Valid() {
		var previous float64
		var at, pe int64
		err := tx.QueryRowContext(ctx, `SELECT m.value,s.observed,s.epoch FROM metrics m JOIN samples s ON s.id=m.sample_id WHERE m.name='energy_total_wh' AND m.quality='ok' AND s.observed<? ORDER BY s.observed DESC LIMIT 1`, v.Observed.UnixNano()).Scan(&previous, &at, &pe)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil && pe == epoch && v.Observed.UnixNano()-at <= int64(90*time.Second) && *m.Value >= previous {
			d := *m.Value - previous
			delta = &d
			intervalStart = at
		}
	}
	if delta != nil {
		_, err := tx.ExecContext(ctx, `INSERT INTO energy_intervals VALUES(?,?,?,?)`, v.ID, intervalStart, v.Observed.UnixNano(), *delta)
		return err
	}
	return nil
}

var Resolutions = []struct {
	Name        string
	Width, Span time.Duration
}{{"raw", 0, 2 * time.Hour}, {"1m", time.Minute, 24 * time.Hour}, {"15m", 15 * time.Minute, 14 * 24 * time.Hour}, {"1h", time.Hour, 83 * 24 * time.Hour}, {"1d", 24 * time.Hour, 365 * 24 * time.Hour}}

func HistoryResolution(request string, from, to, now time.Time) (string, error) {
	if !from.Before(to) || to.After(now.Add(5*time.Second)) {
		return "", errors.New("invalid history range")
	}
	for _, r := range Resolutions {
		if request != "" && request != "auto" && request != r.Name {
			continue
		}
		retention := 365 * 24 * time.Hour
		if r.Name == "raw" {
			retention = 30 * 24 * time.Hour
		}
		if to.Sub(from) <= r.Span && !from.Before(now.Add(-retention)) && (r.Width == 0 || to.Sub(from)/r.Width <= 2000) {
			return r.Name, nil
		}
	}
	return "", errors.New("unsupported history range")
}
func (s *Store) Aggregate(ctx context.Context, name, res string, from, to time.Time) ([]model.Point, error) {
	var width time.Duration
	for _, r := range Resolutions {
		if r.Name == res {
			width = r.Width
		}
	}
	if width == 0 || to.Sub(from)/width > 2000 {
		return nil, errors.New("unsupported aggregation")
	}
	seconds := int64(width / time.Second)
	// Complete minute evidence only; avoid including samples outside [from,to).
	first := from.Truncate(time.Minute)
	if first.Before(from) {
		first = first.Add(time.Minute)
	}
	end := to.Truncate(time.Minute)
	var rows *sql.Rows
	var err error
	if name == "energy_delta_wh" {
		nanos := int64(width)
		rows, err = s.db.QueryContext(ctx, `SELECT ((end-1)/?)*?,SUM(value),MIN(value),MAX(value),COUNT(*),SUM(end-start)*1.0/? FROM energy_intervals WHERE start>=? AND end<=? AND start>=((end-1)/?)*? GROUP BY (end-1)/? ORDER BY (end-1)/? LIMIT 2001`, nanos, seconds, nanos, first.UnixNano(), end.UnixNano(), nanos, nanos, nanos, nanos)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT (bucket/?)*?,SUM(total),MIN(minimum),MAX(maximum),SUM(count),SUM(count)*1.0/(MAX(expected)*?) FROM summaries WHERE metric=? AND bucket>=? AND bucket<? GROUP BY bucket/? ORDER BY bucket/? LIMIT 2001`, seconds, seconds, seconds/60, name, first.Unix(), end.Unix(), seconds, seconds)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	points := map[int64]model.Point{}
	for rows.Next() {
		var bucket int64
		var total float64
		var lo, hi sql.NullFloat64
		var count int
		var coverage float64
		if err = rows.Scan(&bucket, &total, &lo, &hi, &count, &coverage); err != nil {
			return nil, err
		}
		point := model.Point{Time: time.Unix(bucket, 0).UTC(), Count: count, Coverage: math.Min(1, coverage)}
		if count > 0 {
			value := total / float64(count)
			if name == "energy_delta_wh" {
				value = total
			}
			point.Value = &value
			point.Min = &lo.Float64
			point.Max = &hi.Float64
		}
		points[bucket] = point
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := []model.Point{}
	for at := from.Truncate(width); at.Before(to); at = at.Add(width) {
		if len(out) >= 2000 {
			return nil, errors.New("history point limit exceeded")
		}
		point, ok := points[at.Unix()]
		if !ok {
			point = model.Point{Time: at.UTC()}
		}
		out = append(out, point)
	}
	return out, nil
}

func (s *Store) SamplesAfter(ctx context.Context, boot string, seq int64) ([]model.Sample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM samples WHERE boot=? AND sequence>? ORDER BY sequence LIMIT 500`, boot, seq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Sample{}
	for rows.Next() {
		var raw []byte
		var v model.Sample
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = v.UnmarshalJSON(raw); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
