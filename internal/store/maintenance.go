package store

import (
	"context"
	"database/sql"
	"os"
	"time"
)

type Budgets struct {
	PreserveQueue                           bool
	Retention                               time.Duration
	QueueBytes, DatabaseBytes, ReserveBytes int64
}
type Pressure struct {
	Warning                              bool
	Critical                             bool
	QueueBytes, DatabaseBytes, FreeBytes int64
}

// Maintain bounds every transaction to 500 samples. Call repeatedly on subsequent
// maintenance ticks; never run VACUUM or a full-store rewrite during acquisition.
func (s *Store) Maintain(ctx context.Context, path string, b Budgets, now time.Time) (Pressure, error) {
	p := Pressure{}
	st, e := s.Stats(ctx)
	if e != nil {
		return p, e
	}
	p.QueueBytes = st.Bytes
	p.FreeBytes, e = freeBytes(path)
	if e != nil {
		return p, e
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(path + suffix); err == nil {
			p.DatabaseBytes += info.Size()
		}
	}
	p.Warning = p.DatabaseBytes >= 6<<30 || p.FreeBytes < b.ReserveBytes || p.QueueBytes > b.QueueBytes
	// Reusable SQLite pages count toward available application capacity.
	var pages, pageSize int64
	if e = s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&pages); e != nil {
		return p, e
	}
	if e = s.db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); e != nil {
		return p, e
	}
	p.Critical = p.DatabaseBytes-pages*pageSize > b.DatabaseBytes || p.FreeBytes < b.ReserveBytes
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return p, e
	}
	defer tx.Rollback()
	where := "created<?"
	args := []any{now.Add(-b.Retention).UnixMilli()}
	shedQueued := false
	if p.Critical {
		var acknowledged bool
		if e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM samples WHERE queued=0 LIMIT 1)`).Scan(&acknowledged); e != nil {
			return p, e
		}
		if acknowledged {
			where = "queued=0"
		} else {
			where = "queued=1"
			shedQueued = true
		}
		args = nil
	} else if st.Bytes > b.QueueBytes {
		where = "queued=1"
		args = nil
	}
	if b.PreserveQueue {
		if where == "queued=1" {
			where = "0"
			args = nil
		} else {
			where = "(" + where + ") AND queued=0"
		}
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,bytes,created,queued FROM samples WHERE `+where+` ORDER BY created,rowid LIMIT 500`, args...)

	if e != nil {
		return p, e
	}
	type item struct {
		id      string
		bytes   int64
		created int64
		queued  bool
	}
	items := []item{}
	for rows.Next() {
		var v item
		if e = rows.Scan(&v.id, &v.bytes, &v.created, &v.queued); e != nil {
			rows.Close()
			return p, e
		}
		items = append(items, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return p, e
	}
	for _, v := range items {
		if v.queued {
			if !shedQueued && v.created >= now.Add(-b.Retention).UnixMilli() && st.Bytes <= b.QueueBytes {
				continue
			}
			st.Bytes -= v.bytes
			if e = recordLoss(ctx, tx, v.id, "storage_budget_or_age", now); e != nil {
				return p, e
			}
			if e = releaseBatch(ctx, tx, v.id); e != nil {
				return p, e
			}
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM samples WHERE id=?`, v.id); e != nil {
			return p, e
		}
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM loss_ranges WHERE id IN(SELECT id FROM loss_ranges WHERE recorded<? LIMIT 500)`, now.Add(-365*24*time.Hour).UnixMilli()); e != nil {
		return p, e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM batches WHERE id IN(SELECT id FROM batches WHERE created<? AND NOT EXISTS(SELECT 1 FROM outbound WHERE batch_id=batches.id) LIMIT 500)`, now.Add(-b.Retention).UnixMilli()); e != nil {
		return p, e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM summaries WHERE bucket<?`, now.Add(-365*24*time.Hour).Unix()); e != nil {
		return p, e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM energy_intervals WHERE end<?`, now.Add(-365*24*time.Hour).UnixNano()); e != nil {
		return p, e
	}
	if e = tx.Commit(); e != nil {
		return p, e
	}
	if _, e = s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`); e != nil {
		return p, e
	}
	_, e = s.db.ExecContext(ctx, `PRAGMA incremental_vacuum(128)`)
	return p, e
}
func releaseBatch(ctx context.Context, tx *sql.Tx, id string) error {
	var batch sql.NullString
	if e := tx.QueryRowContext(ctx, `SELECT batch_id FROM outbound WHERE sample_id=?`, id).Scan(&batch); e != nil && e != sql.ErrNoRows {
		return e
	}
	if !batch.Valid {
		return nil
	}
	if _, e := tx.ExecContext(ctx, `UPDATE outbound SET batch_id=NULL WHERE batch_id=?`, batch.String); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, `DELETE FROM batches WHERE id=?`, batch.String)
	return e
}
