// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dev-engined is the dev platform's engine. systemd starts it as the user with its socket, and it
// exits when idle. Run with the argument hold, in Podman's user namespace, it makes a network namespace and holds it.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/engine"
	"github.com/a-h-i/autark8s/dev-platform/internal/hold"
	"github.com/a-h-i/autark8s/dev-platform/internal/serve"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// caTimeout bounds finishing a removal of the CA cut off, as the engine starts.
const caTimeout = 30 * time.Second

// init keeps main on the process's main thread, whose network namespace is the process's to others.
func init() { runtime.LockOSThread() }

func main() {
	log.SetFlags(0)
	if len(os.Args) == 2 && os.Args[1] == "hold" {
		holdNetwork()
		return
	}
	runtime.UnlockOSThread()
	if len(os.Args) != 1 {
		log.Fatal("usage: autark8s-dev-engined [hold]")
	}
	if os.Getuid() == 0 {
		log.Fatal("autark8s-dev-engined: runs as a user, never as root")
	}
	listener, err := serve.SystemdListener("autark8s-dev-engined.socket")
	if err != nil {
		log.Fatalf("autark8s-dev-engined: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	dir, err := engine.StateDir()
	if err != nil {
		log.Fatalf("autark8s-dev-engined: %v", err)
	}
	store, err := engine.OpenStore(ctx, dir)
	if err != nil {
		log.Fatalf("autark8s-dev-engined: %v", err)
	}
	defer store.Close()
	socket, err := protocol.EngineSocket()
	if err != nil {
		log.Fatalf("autark8s-dev-engined: %v", err)
	}
	serverHost, err := engine.NewServerHost(dir, filepath.Dir(socket))
	if err != nil {
		log.Fatalf("autark8s-dev-engined: %v", err)
	}
	program, err := os.Executable()
	if err != nil {
		log.Fatalf("autark8s-dev-engined: %v", err)
	}
	e := engine.New(store, protocol.NewNetClient(protocol.NetSocket), engine.NewSysfs(), engine.HeldInsides{Holder: program}, serverHost, engine.NewServiceHost(dir, filepath.Dir(socket)))
	finishing, cancel := context.WithTimeout(ctx, caTimeout)
	if err := e.FinishCARemoval(finishing); err != nil {
		log.Printf("autark8s-dev-engined: the CA: %v", err)
	}
	cancel()
	if err := serve.Serve(ctx, listener, engine.NewHandler(e), engine.DefaultLimits, nil); err != nil {
		log.Printf("autark8s-dev-engined: %v", err)
		os.Exit(1)
	}
}

// holdNetwork holds a network namespace until systemd stops it.
func holdNetwork() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := hold.Run(ctx); err != nil {
		log.Fatalf("autark8s-dev-engined hold: %v", err)
	}
}
