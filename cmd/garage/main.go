// Command garage runs the garage manager: one web server over plain HTTP,
// with its database in a data folder.
//
//	garage [-addr :8080] [-data folder]
//
// "garage reset-password [-data folder]" removes a forgotten password and
// signs out every browser. The next visit to the app shows the setup screen.
// It works while the app is running.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"garage/internal/app"
	"garage/internal/clock"
)

// version is the app's version. A release build sets it with
// -ldflags "-X main.version=1.0.0", and a local build shows "dev".
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "reset-password" {
		resetPassword(os.Args[2:])
		return
	}
	addr := flag.String("addr", ":8080", "the address to serve plain HTTP on")
	data := flag.String("data", "data", "the folder for the database")
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "garage: unexpected %q; to reset the password, run: garage reset-password -data <folder>\n", flag.Arg(0))
		os.Exit(2)
	}

	if err := run(*addr, *data); err != nil {
		slog.Error("the app stopped", "err", err)
		os.Exit(1)
	}
}

func resetPassword(args []string) {
	flags := flag.NewFlagSet("garage reset-password", flag.ExitOnError)
	data := flags.String("data", "data", "the folder for the database")
	flags.Parse(args)
	if flags.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "garage reset-password: unexpected %q; the only option is -data <folder>\n", flags.Arg(0))
		os.Exit(2)
	}
	if err := app.ResetPassword(context.Background(), *data); err != nil {
		fmt.Fprintf(os.Stderr, "garage reset-password: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("The password is removed and every browser is signed out. Open the app to choose a new password.")
}

func run(addr, dataDir string) error {
	a, err := app.New(app.Config{DataDir: dataDir, Clock: clock.System{}, Version: version})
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
