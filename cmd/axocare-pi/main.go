package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TavoJG/axocare-v2/internal/alerts"
	"github.com/TavoJG/axocare-v2/internal/config"
	"github.com/TavoJG/axocare-v2/internal/service"
	"github.com/TavoJG/axocare-v2/internal/store"
)

var version = "development"

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	path := flag.String("config", "/etc/axocare/pi.yaml", "versioned YAML configuration")
	check := flag.Bool("check-config", false, "validate configuration and credential without accessing hardware or database")
	smoke := flag.String("sqlite-smoke", "", "create a disposable database and verify write/read/reopen integrity")
	maintenance := flag.Duration("maintenance", -1, "suppress notification delivery for 0..2h (zero ends maintenance)")
	backup := flag.String("backup", "", "create a consistent private SQLite backup at a new path")
	showVersion := flag.Bool("version", false, "print build version")
	flag.Parse()
	invalidMaintenance := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "maintenance" && (*maintenance < 0 || *maintenance > 2*time.Hour) {
			invalidMaintenance = true
		}
	})
	if invalidMaintenance {
		return fmt.Errorf("maintenance must be between zero and two hours")
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	if *smoke != "" {
		return sqliteSmoke(*smoke)
	}
	c, e := config.Load(*path)
	if e != nil {
		return e
	}
	if *check {
		if c.UploadEnabled {
			if _, e = config.ReadToken(c.TokenFile); e != nil {
				return e
			}
		}
		if c.AlertsEnabled {
			_, e = alerts.ReadCredentials(c.PushoverFile)
		}
		return e
	}
	if *maintenance >= 0 || *backup != "" {
		db, err := store.Open(c.Database)
		if err != nil {
			return err
		}
		defer db.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if *backup != "" {
			return db.Backup(ctx, *backup)
		}
		if *maintenance > 2*time.Hour {
			return fmt.Errorf("maintenance is limited to two hours")
		}
		_, err = db.Database().ExecContext(ctx, `INSERT INTO metadata(key,value) VALUES('maintenance_until',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, time.Now().Add(*maintenance).UTC().Format(time.RFC3339Nano))
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return service.Run(ctx, c, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
}
func sqliteSmoke(path string) error {
	// Smoke mode refuses to modify an existing installation database.
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	db, e := store.Open(path)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if e = db.Smoke(ctx); e != nil {
		db.Close()
		return e
	}
	if e = db.Close(); e != nil {
		return e
	}
	db, e = store.Open(path)
	if e != nil {
		return e
	}
	defer db.Close()
	return db.Integrity(ctx)
}
