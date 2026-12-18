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

	"github.com/octaviojg/axocare-v2/internal/config"
	"github.com/octaviojg/axocare-v2/internal/service"
	"github.com/octaviojg/axocare-v2/internal/store"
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
	showVersion := flag.Bool("version", false, "print build version")
	flag.Parse()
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
		_, e = config.ReadToken(c.TokenFile)
		return e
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
