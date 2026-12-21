package store

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"time"

	"github.com/mattn/go-sqlite3"
)

// Backup uses SQLite's online backup API, including committed WAL data. It refuses overwrite.
func (s *Store) Backup(ctx context.Context, path string) (result error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			_ = os.Remove(path)
		}
	}()
	u := url.URL{Scheme: "file", Path: path}
	destination, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return err
	}
	defer destination.Close()
	source, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := destination.Conn(ctx)
	if err != nil {
		return err
	}
	defer target.Close()
	err = target.Raw(func(dst any) error {
		return source.Raw(func(src any) error {
			backup, e := dst.(*sqlite3.SQLiteConn).Backup("main", src.(*sqlite3.SQLiteConn), "main")
			if e != nil {
				return e
			}
			for {
				if e = ctx.Err(); e != nil {
					_ = backup.Finish()
					return e
				}
				done, stepErr := backup.Step(128)
				if stepErr != nil {
					_ = backup.Finish()
					return stepErr
				}
				if done {
					break
				}
				select {
				case <-ctx.Done():
					_ = backup.Finish()
					return ctx.Err()
				case <-time.After(time.Millisecond):
				}
			}
			return backup.Finish()
		})
	})
	if err != nil {
		return err
	}
	var integrity string
	if err = target.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return errors.New("backup integrity check failed")
	}
	return nil
}
