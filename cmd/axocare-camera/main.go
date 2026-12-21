package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/TavoJG/axocare-v2/internal/camera"
	"github.com/TavoJG/axocare-v2/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	path := flag.String("config", "/etc/axocare/camera.yaml", "camera YAML configuration")
	check := flag.Bool("check-config", false, "validate configuration only")
	flag.Parse()
	c, err := camera.Load(*path)
	if err != nil {
		return err
	}
	if *check {
		return nil
	}
	if err = os.MkdirAll(filepath.Dir(c.Database), 0700); err != nil {
		return err
	}
	db, err := store.Open(c.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	cameraServer := camera.New(c, db)
	server := &http.Server{Addr: c.Listen, Handler: cameraServer.Handler(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	errs := make(chan error, 2)
	go func() { errs <- cameraServer.Run(ctx) }()
	go func() { errs <- server.ListenAndServe() }()
	received := 0
	select {
	case <-ctx.Done():
	case err = <-errs:
		received = 1
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	_ = server.Shutdown(shutdown)
	// Reap both owners before closing the persistent budget database.
	for received < 2 {
		select {
		case workerErr := <-errs:
			received++
			if err == nil && workerErr != http.ErrServerClosed {
				err = workerErr
			}
		case <-shutdown.Done():
			return shutdown.Err()
		}
	}
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
