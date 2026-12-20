// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command adi-bridge writes DNS for external-dns and cert-manager through the ADI drivers of a cluster's providers.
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

	"github.com/a-h-i/autark8s/adi/bridge"
)

// version is the release's, set by the linker.
var version = "dev"

const usage = "usage: adi-bridge webhook --provider <name> [--config <folder>] [--sockets <folder>] [--debug]\n" +
	"       adi-bridge rfc2136 [--config <folder>] [--sockets <folder>] [--debug]\n" +
	"\n" +
	"  webhook   external-dns's webhook provider, for one provider, on 127.0.0.1:8888\n" +
	"  rfc2136   the RFC 2136 server for cert-manager's rfc2136 solver, for every provider, on port 5353, UDP and TCP\n" +
	"\n" +
	"Both answer /healthz on port 8080, and /drivers, with a line per provider, and /drivers/<provider>, which fails\n" +
	"while that provider's driver doesn't answer. The config folder, /etc/adi-bridge by default, holds bridge.yaml,\n" +
	"writers/<provider>/<credential> and, for rfc2136, tsig/<provider>. Each provider's driver serves gRPC on\n" +
	"<provider>/adi.sock in the sockets folder, /run/adi by default.\n"

// stopTimeout bounds how long the servers wait for running requests once they are told to stop.
const stopTimeout = 10 * time.Second

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("adi-bridge stops", "error", err)
		os.Exit(1)
	}
}

// server is an HTTP or a DNS server.
type server struct {
	serve func() error
	stop  func(context.Context) error
}

func run(args []string) error {
	if len(args) == 0 || (args[0] != "webhook" && args[0] != "rfc2136") {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	flags := flag.NewFlagSet(args[0], flag.ExitOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	folder := flags.String("config", "/etc/adi-bridge", "")
	name := flags.String("provider", "", "")
	sockets := flags.String("sockets", "/run/adi", "")
	debug := flags.Bool("debug", false, "")
	_ = flags.Parse(args[1:])
	if flags.NArg() > 0 || (args[0] == "webhook") != (*name != "") {
		flags.Usage()
		os.Exit(2)
	}
	if *debug {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}

	told, cancelTold := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelTold()
	// Ends after the servers, so an update in progress goes on.
	updating, stopUpdating := context.WithCancel(context.Background())
	defer stopUpdating()

	files := bridge.Files(*folder)
	configs, err := files.Providers()
	if err != nil {
		return err
	}
	if args[0] == "webhook" {
		config := configs[*name]
		if config == nil {
			return fmt.Errorf("%s/bridge.yaml has no provider %s", *folder, *name)
		}
		configs = map[string]*bridge.ProviderConfig{*name: config}
	}
	// /healthz answers while the bridge waits for its drivers, so its liveness probe leaves it waiting.
	health := http.NewServeMux()
	health.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	servers := []server{httpServer(":8080", health)}
	// Health, then webhook's server or rfc2136's two.
	failed := make(chan error, 3)
	go func() { failed <- servers[0].serve() }()
	providers, err := bridge.Open(told, files, configs, *sockets)
	if err != nil {
		return err
	}
	drivers := bridge.Drivers(providers)
	health.Handle("GET /drivers", drivers)
	health.Handle("GET /drivers/{provider}", drivers)

	if args[0] == "webhook" {
		servers = append(servers, httpServer("127.0.0.1:8888", bridge.Webhook(providers[*name])))
	} else {
		updates, err := bridge.UpdateServers(updating, ":5353", files, providers)
		if err != nil {
			return err
		}
		for _, s := range updates {
			servers = append(servers, server{s.ListenAndServe, s.ShutdownContext})
		}
	}

	for _, s := range servers[1:] {
		go func() { failed <- s.serve() }()
	}
	slog.Info("adi-bridge serves", "version", version, "as", args[0], "providers", len(providers))
	select {
	case err = <-failed:
	case <-told.Done():
	}
	stopping, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	for _, s := range servers {
		_ = s.stop(stopping)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func httpServer(address string, handler http.Handler) server {
	s := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	return server{s.ListenAndServe, s.Shutdown}
}
