// Command garage runs the garage manager: one web server over plain HTTP,
// with its database in a data folder.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"garage/internal/app"
	"garage/internal/clock"
)

func main() {
	addr := flag.String("addr", ":8080", "the address to serve plain HTTP on")
	data := flag.String("data", "data", "the folder for the database")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		slog.Error("the app stopped", "err", err)
		os.Exit(1)
	}
}

func run(addr, dataDir string) error {
	a, err := app.New(app.Config{DataDir: dataDir, Clock: clock.System{}})
	if err != nil {
		return err
	}
	defer a.Close()

	srv := &http.Server{
		Addr:              addr,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute, // parts receipts can be large uploads
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errs := make(chan error, 1)
	go func() {
		slog.Info("serving", "addr", addr, "data", dataDir)
		errs <- srv.ListenAndServe()
	}()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
