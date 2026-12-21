// Package store owns SQLite transactions, durable queue state, and bounded reads.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/TavoJG/axocare-v2/internal/model"
)

const schema = `
CREATE TABLE samples (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL CHECK(kind IN ('sensor','power')),
 boot TEXT NOT NULL, sequence INTEGER NOT NULL, observed INTEGER, uptime INTEGER NOT NULL,
 created INTEGER NOT NULL, payload BLOB NOT NULL, bytes INTEGER NOT NULL,
 epoch INTEGER NOT NULL DEFAULT 0, queued INTEGER NOT NULL DEFAULT 1, UNIQUE(boot,sequence)
);
CREATE INDEX samples_time ON samples(observed,id);
CREATE INDEX samples_created ON samples(created);
CREATE INDEX samples_queue_created ON samples(queued,created);
CREATE TABLE metrics (
 sample_id TEXT NOT NULL REFERENCES samples(id) ON DELETE CASCADE,
 name TEXT NOT NULL, value REAL, quality TEXT NOT NULL,
 observed INTEGER, ordinal INTEGER NOT NULL, attempted INTEGER NOT NULL, PRIMARY KEY(sample_id,name)
);
CREATE INDEX metrics_time ON metrics(name,observed,sample_id);
CREATE INDEX metrics_latest ON metrics(name,ordinal DESC);
CREATE INDEX metrics_valid_latest ON metrics(name,ordinal DESC) WHERE quality='ok';
CREATE TABLE batches (
 id TEXT PRIMARY KEY, payload BLOB NOT NULL, mode TEXT NOT NULL,
 state TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0,
 next_attempt INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL
);
CREATE INDEX batches_due ON batches(state,next_attempt,created);
CREATE TABLE outbound (
 sample_id TEXT PRIMARY KEY REFERENCES samples(id) ON DELETE CASCADE,
 batch_id TEXT REFERENCES batches(id), state TEXT NOT NULL DEFAULT 'pending', bytes INTEGER NOT NULL
);
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO metadata VALUES ('lost','0'),('energy_epoch','0'),('queue_bytes','0'),('queue_count','0');
CREATE INDEX outbound_batch ON outbound(batch_id);
CREATE TRIGGER queue_insert AFTER INSERT ON outbound BEGIN
 UPDATE metadata SET value=CAST(value AS INTEGER)+NEW.bytes WHERE key='queue_bytes';
 UPDATE metadata SET value=CAST(value AS INTEGER)+1 WHERE key='queue_count';
END;
CREATE TRIGGER queue_delete AFTER DELETE ON outbound BEGIN
 UPDATE samples SET queued=0 WHERE id=OLD.sample_id;
 UPDATE metadata SET value=CAST(value AS INTEGER)-OLD.bytes WHERE key='queue_bytes';
 UPDATE metadata SET value=CAST(value AS INTEGER)-1 WHERE key='queue_count';
END;
CREATE TABLE loss_ranges (
 id INTEGER PRIMARY KEY, recorded INTEGER NOT NULL, reason TEXT NOT NULL,
 boot TEXT NOT NULL, first_sequence INTEGER NOT NULL, last_sequence INTEGER NOT NULL,
 first_observed INTEGER, last_observed INTEGER, count INTEGER NOT NULL
);
CREATE TABLE calibrations (version TEXT PRIMARY KEY, offset_c REAL NOT NULL);
INSERT INTO calibrations VALUES ('uncalibrated-v1',0);
`

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	u := url.URL{Scheme: "file", Path: path}
	q := url.Values{"_auto_vacuum": {"incremental"}, "_journal_mode": {"WAL"}, "_synchronous": {"FULL"}, "_foreign_keys": {"on"}, "_busy_timeout": {"5000"}, "_txlock": {"immediate"}}
	u.RawQuery = q.Encode()
	db, e := sql.Open("sqlite3", u.String())
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if e = db.PingContext(ctx); e == nil {
		e = s.migrate(ctx)
	}
	if e != nil {
		db.Close()
		return nil, e
	}
	return s, nil
}
func (s *Store) Close() error { return s.db.Close() }
func (s *Store) migrate(ctx context.Context) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, checksum TEXT NOT NULL, applied_at TEXT NOT NULL)`); e != nil {
		return e
	}
	migrations := []string{schema, localSchema}
	rows, e := tx.QueryContext(ctx, `SELECT version,checksum FROM schema_migrations ORDER BY version`)
	if e != nil {
		return e
	}
	applied := map[int]string{}
	for rows.Next() {
		var n int
		var hash string
		if e = rows.Scan(&n, &hash); e != nil {
			rows.Close()
			return e
		}
		applied[n] = hash
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for n, hash := range applied {
		if n < 1 || n > len(migrations) {
			return errors.New("database schema is newer than this application")
		}
		if hash != fmt.Sprintf("%x", sha256.Sum256([]byte(migrations[n-1]))) {
			return errors.New("migration checksum mismatch")
		}
	}
	for i, migration := range migrations {
		if _, ok := applied[i+1]; ok {
			continue
		}
		if _, e = tx.ExecContext(ctx, migration); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO schema_migrations VALUES(?,?,?)`, i+1, fmt.Sprintf("%x", sha256.Sum256([]byte(migration))), time.Now().UTC().Format(time.RFC3339Nano)); e != nil {
			return e
		}
	}
	return tx.Commit()
}

// BindDevice prevents reusing an installation's history with another identity.
func (s *Store) BindDevice(ctx context.Context, device string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = bindDevice(ctx, tx, device); e != nil {
		return e
	}
	return tx.Commit()
}
func bindDevice(ctx context.Context, tx *sql.Tx, device string) error {
	var current string
	e := tx.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key='device_id'`).Scan(&current)
	if e == sql.ErrNoRows {
		_, e = tx.ExecContext(ctx, `INSERT INTO metadata(key,value) VALUES('device_id',?)`, device)
		return e
	}
	if e != nil {
		return e
	}
	if current != device {
		return errors.New("database belongs to another installation")
	}
	return nil
}

func observed(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixNano()
}
func (s *Store) Save(ctx context.Context, v model.Sample, now time.Time) error {
	return s.SaveWithQueue(ctx, v, now, true)
}

// SaveWithQueue preserves history without creating remote backlog in local-only mode.
func (s *Store) SaveWithQueue(ctx context.Context, v model.Sample, now time.Time, enqueue bool) error {
	if v.ID == "" || v.Boot == "" || v.Sequence < 0 || v.Uptime < 0 {
		return errors.New("invalid sample identity")
	}
	names := model.PowerMetrics
	if v.Kind == "sensor" {
		names = model.SensorMetrics
	} else if v.Kind != "power" {
		return errors.New("invalid sample kind")
	}
	if len(v.Metrics) != len(names) {
		return errors.New("incomplete sample")
	}
	for _, n := range names {
		m, ok := v.Metrics[n]
		if !ok {
			return errors.New("missing metric")
		}
		v.Metrics[n] = model.Check(n, m)
	}
	payload, e := json.Marshal(v)
	if e != nil {
		return e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var epoch int64
	if v.Kind == "power" {
		if e = tx.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key='energy_epoch'`).Scan(&epoch); e != nil {
			return e
		}
		m := v.Metrics["energy_total_wh"]
		if m.Valid() {
			var previous float64
			var boot string
			e = tx.QueryRowContext(ctx, `SELECT m.value,s.boot FROM metrics m JOIN samples s ON s.id=m.sample_id WHERE m.name='energy_total_wh' AND m.quality='ok' ORDER BY m.ordinal DESC LIMIT 1`).Scan(&previous, &boot)
			if e != nil && e != sql.ErrNoRows {
				return e
			}
			if e == sql.ErrNoRows || boot != v.Boot || *m.Value < previous {
				epoch++
				if _, e = tx.ExecContext(ctx, `UPDATE metadata SET value=? WHERE key='energy_epoch'`, epoch); e != nil {
					return e
				}
			}
		}
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO samples(id,kind,boot,sequence,observed,uptime,created,payload,bytes,epoch,queued) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, v.ID, v.Kind, v.Boot, v.Sequence, observed(v.Observed), v.Uptime, now.UnixMilli(), payload, len(payload), epoch, enqueue); e != nil {
		return e
	}
	for _, n := range names {
		m := v.Metrics[n]
		if _, e = tx.ExecContext(ctx, `INSERT INTO metrics(sample_id,name,value,quality,observed,ordinal,attempted) VALUES(?,?,?,?,?,(SELECT rowid FROM samples WHERE id=?),?)`, v.ID, n, m.Value, m.Quality, observed(v.Observed), v.ID, n != "energy_total_wh" || v.EnergyAttempt || m.Quality != "unavailable"); e != nil {
			return e
		}
	}
	if enqueue {
		if _, e = tx.ExecContext(ctx, `INSERT INTO outbound(sample_id,bytes) VALUES(?,?)`, v.ID, len(payload)); e != nil {
			return e
		}
	}
	if e = addSummaries(ctx, tx, v, epoch); e != nil {
		return e
	}
	return tx.Commit()
}

type Stats struct{ Bytes, Count, Lost int64 }

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var v Stats
	e := s.db.QueryRowContext(ctx, `SELECT (SELECT CAST(value AS INTEGER) FROM metadata WHERE key='queue_bytes'),(SELECT CAST(value AS INTEGER) FROM metadata WHERE key='queue_count'),(SELECT CAST(value AS INTEGER) FROM metadata WHERE key='lost')`).Scan(&v.Bytes, &v.Count, &v.Lost)
	return v, e
}

type StoredBatch struct {
	ID, Mode string
	Payload  []byte
	Attempts int
	Next     time.Time
}

func (s *Store) Pending(ctx context.Context, mode string, now time.Time) (*StoredBatch, error) {
	var b StoredBatch
	var ms int64
	e := s.db.QueryRowContext(ctx, `SELECT id,mode,payload,attempts,next_attempt FROM batches WHERE state='pending' AND mode=? AND next_attempt<=? ORDER BY created,id LIMIT 1`, mode, now.UnixMilli()).Scan(&b.ID, &b.Mode, &b.Payload, &b.Attempts, &ms)
	if e == sql.ErrNoRows {
		return nil, nil
	}
	b.Next = time.UnixMilli(ms)
	return &b, e
}
func (s *Store) CreateBatch(ctx context.Context, device, mode string, now time.Time, sent *time.Time, h model.Health) (*StoredBatch, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = bindDevice(ctx, tx, device); e != nil {
		return nil, e
	}
	// Keep live batches within the current reporting window; replay owns older records.
	filter := "s.created>=? AND s.created<=?"
	cutoff := now.Add(-30 * time.Second).UnixMilli()
	if mode == "replay" {
		filter = "(s.created<? OR s.created>?)"
	}
	rows, e := tx.QueryContext(ctx, `SELECT s.payload FROM outbound o JOIN samples s ON s.id=o.sample_id WHERE o.state='pending' AND o.batch_id IS NULL AND `+filter+` ORDER BY s.created,s.sequence LIMIT 500`, cutoff, now.Add(5*time.Second).UnixMilli())
	if e != nil {
		return nil, e
	}
	b := model.Batch{Version: 1, ID: model.ID(), Device: device, Mode: mode, Sent: sent, Health: h, Sensors: []model.Sample{}, Power: []model.Sample{}}
	size := 0
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return nil, e
		}
		if size+len(raw) > 240*1024 {
			break
		}
		size += len(raw)
		var v model.Sample
		if e = json.Unmarshal(raw, &v); e != nil {
			rows.Close()
			return nil, e
		}
		if v.Kind == "sensor" {
			b.Sensors = append(b.Sensors, v)
		} else {
			b.Power = append(b.Power, v)
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if mode == "replay" && len(b.IDs()) == 0 {
		return nil, nil
	}
	raw, e := json.Marshal(b)
	if e != nil {
		return nil, e
	}
	if len(raw) > 262144 {
		return nil, errors.New("batch exceeds wire limit")
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO batches(id,payload,mode,created) VALUES(?,?,?,?)`, b.ID, raw, mode, now.UnixMilli()); e != nil {
		return nil, e
	}
	for _, id := range b.IDs() {
		if _, e = tx.ExecContext(ctx, `UPDATE outbound SET batch_id=? WHERE sample_id=? AND batch_id IS NULL`, b.ID, id); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return &StoredBatch{ID: b.ID, Mode: mode, Payload: raw}, nil
}
func (s *Store) Retry(ctx context.Context, id string, next time.Time) error {
	_, e := s.db.ExecContext(ctx, `UPDATE batches SET attempts=attempts+1,next_attempt=? WHERE id=? AND state='pending'`, next.UnixMilli(), id)
	return e
}
func (s *Store) Ack(ctx context.Context, b StoredBatch, a model.Ack) error {
	var sent model.Batch
	if e := json.Unmarshal(b.Payload, &sent); e != nil {
		return e
	}
	want := map[string]bool{}
	for _, id := range sent.IDs() {
		want[id] = true
	}
	if a.ID != b.ID || a.ServerTime.IsZero() || len(a.IDs) != len(want) || a.Duplicates < 0 || a.Duplicates > len(want) {
		return errors.New("invalid batch acknowledgement")
	}
	for _, id := range a.IDs {
		if !want[id] {
			return errors.New("invalid accepted sample IDs")
		}
		delete(want, id)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `DELETE FROM outbound WHERE batch_id=?`, b.ID); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM batches WHERE id=?`, b.ID); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) Quarantine(ctx context.Context, id string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `UPDATE batches SET state='quarantine' WHERE id=?`, id); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE outbound SET state='quarantine' WHERE batch_id=?`, id); e != nil {
		return e
	}
	return tx.Commit()
}

// Expire retires only explicitly rejected members and releases valid members for a new batch.
func (s *Store) Expire(ctx context.Context, b StoredBatch, ids []string, now time.Time) error {
	var wire model.Batch
	if e := json.Unmarshal(b.Payload, &wire); e != nil {
		return e
	}
	members := map[string]bool{}
	for _, id := range wire.IDs() {
		members[id] = true
	}
	if len(ids) == 0 {
		return errors.New("empty rejection")
	}
	for _, id := range ids {
		if !members[id] {
			return errors.New("rejected sample is not a unique batch member")
		}
		delete(members, id)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, id := range ids {
		if e = recordLoss(ctx, tx, id, "retention_expired", now); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM outbound WHERE sample_id=?`, id); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, `UPDATE outbound SET batch_id=NULL WHERE batch_id=?`, b.ID); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM batches WHERE id=?`, b.ID); e != nil {
		return e
	}
	return tx.Commit()
}
func recordLoss(ctx context.Context, tx *sql.Tx, id, reason string, now time.Time) error {
	r, e := tx.ExecContext(ctx, `INSERT INTO loss_ranges(recorded,reason,boot,first_sequence,last_sequence,first_observed,last_observed,count) SELECT ?,?,boot,sequence,sequence,observed,observed,1 FROM samples WHERE id=? AND EXISTS(SELECT 1 FROM outbound WHERE sample_id=?)`, now.UnixMilli(), reason, id, id)
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `UPDATE metadata SET value=CAST(value AS INTEGER)+? WHERE key='lost'`, n)
	return e
}

// Latest returns the latest attempt and latest valid reading for a metric.
type Reading struct {
	Metric   model.Metric
	Observed *time.Time
	Boot     string
	Uptime   int64
}

func (s *Store) Latest(ctx context.Context, name string, valid bool) (Reading, error) {
	var v Reading
	var ms sql.NullInt64
	var value sql.NullFloat64
	condition := ""
	if valid {
		condition = " AND m.quality='ok'"
	}
	e := s.db.QueryRowContext(ctx, `SELECT m.value,m.quality,s.observed,s.boot,s.uptime FROM metrics m JOIN samples s ON s.id=m.sample_id WHERE m.name=? AND m.attempted=1`+condition+` ORDER BY m.ordinal DESC LIMIT 1`, name).Scan(&value, &v.Metric.Quality, &ms, &v.Boot, &v.Uptime)
	if e == sql.ErrNoRows {
		v.Metric = model.Invalid("unavailable")
		return v, nil
	}
	if value.Valid {
		v.Metric.Value = &value.Float64
	}
	if ms.Valid {
		t := time.Unix(0, ms.Int64).UTC()
		v.Observed = &t
	}
	return v, e
}
func (s *Store) History(ctx context.Context, name string, from, to time.Time) ([]model.Point, error) {
	energy := name == "energy_delta_wh"
	if energy {
		name = "energy_total_wh"
	}
	query := `SELECT m.value,m.quality,s.observed,s.epoch FROM metrics m JOIN samples s ON s.id=m.sample_id WHERE m.name=? AND m.attempted=1 AND s.observed>=? AND s.observed<? ORDER BY s.observed,s.sequence LIMIT 2001`
	var previous *float64
	var prevTime time.Time
	var prevEpoch int64
	if energy {
		var v float64
		var ms int64
		err := s.db.QueryRowContext(ctx, `SELECT m.value,s.observed,s.epoch FROM metrics m JOIN samples s ON s.id=m.sample_id WHERE m.name='energy_total_wh' AND m.quality='ok' AND m.attempted=1 AND m.observed<? AND m.observed>=? ORDER BY m.observed DESC LIMIT 1`, from.UnixNano(), from.Add(-90*time.Second).UnixNano()).Scan(&v, &ms, &prevEpoch)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if err == nil {
			previous = &v
			prevTime = time.Unix(0, ms).UTC()
		}
	}
	rows, e := s.db.QueryContext(ctx, query, name, from.UnixNano(), to.UnixNano())
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	points := []model.Point{}
	for rows.Next() {
		var v sql.NullFloat64
		var quality string
		var ms, epoch int64
		if e = rows.Scan(&v, &quality, &ms, &epoch); e != nil {
			return nil, e
		}
		t := time.Unix(0, ms).UTC()
		value := (*float64)(nil)
		if quality == "ok" && v.Valid {
			vv := v.Float64
			value = &vv
		}
		if energy {
			counter := value
			value = nil
			if counter != nil && previous != nil && epoch == prevEpoch && t.Sub(prevTime) > 0 && t.Sub(prevTime) <= 90*time.Second && *counter >= *previous {
				delta := *counter - *previous
				value = &delta
			}
			if counter != nil {
				previous = counter
				prevTime = t
				prevEpoch = epoch
			}
		}
		if t.Before(from) {
			continue
		}
		p := model.Point{Time: t, Value: value, Min: value, Max: value}
		if value != nil {
			p.Count = 1
			p.Coverage = 1
		}
		points = append(points, p)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if len(points) > 2000 {
		return nil, errors.New("history point limit exceeded")
	}
	return points, nil
}
func (s *Store) Check(ctx context.Context) error {
	var v int
	return s.db.QueryRowContext(ctx, "SELECT 1").Scan(&v)
}
func (s *Store) Integrity(ctx context.Context) error {
	var result string
	if e := s.db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&result); e != nil {
		return e
	}
	if strings.TrimSpace(result) != "ok" {
		return errors.New("SQLite integrity check failed")
	}
	return nil
}
