package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/charlesbine/detent/internal/config"
	"github.com/charlesbine/detent/internal/server"
	"github.com/charlesbine/detent/internal/store"
)

func main() {
	role := "serve"
	if len(os.Args) > 1 && (os.Args[1] == "serve" || os.Args[1] == "agent") {
		role = os.Args[1]
		os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
	}
	flags := flag.NewFlagSet("detent "+role, flag.ExitOnError)
	configPath := flags.String("config", "examples/detent.demo.yaml", "path to detent.yaml")
	listen := flags.String("listen", "127.0.0.1:7777", "HTTP listen address")
	dataPath := flags.String("data", defaultDataPath(), "path to SQLite history")
	_ = flags.Parse(os.Args[1:])
	if err := requireLoopback(*listen); err != nil {
		fatal("listen address", err)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fatal("load configuration", err)
	}
	if err := os.MkdirAll(filepath.Dir(*dataPath), 0o700); err != nil {
		fatal("create data directory", err)
	}
	actionStore, err := store.Open(*dataPath)
	if err != nil {
		fatal("open action history", err)
	}
	defer actionStore.Close()

	app := server.New(cfg, actionStore, server.Options{ServeUI: role == "serve"})
	httpServer := &http.Server{Addr: *listen, Handler: app.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		slog.Info("detent ready", "role", role, "listen", "http://"+*listen, "host", cfg.Host.ID)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal("serve", err)
		}
	}()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdown); err != nil {
		slog.Error("shutdown", "error", err)
	}
}

func requireLoopback(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%q is not loopback; remote control is not implemented safely", address)
	}
	return nil
}

func defaultDataPath() string {
	root, err := os.UserConfigDir()
	if err != nil {
		return "detent.sqlite"
	}
	return filepath.Join(root, "detent", "detent.sqlite")
}

func fatal(action string, err error) {
	fmt.Fprintf(os.Stderr, "detent: %s: %v\n", action, err)
	os.Exit(1)
}
