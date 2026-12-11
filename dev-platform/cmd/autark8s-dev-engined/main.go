// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dev-engined is the dev platform's engine. systemd starts it as the user with its socket, and it
// exits when idle.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/a-h-i/autark8s/dev-platform/internal/engine"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func main() {
	log.SetFlags(0)
	if os.Getuid() == 0 {
		log.Fatal("autark8s-dev-engined: runs as a user, never as root")
	}
	listener, err := systemdListener()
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
	servers, err := engine.NewServers(dir, filepath.Dir(socket))
	if err != nil {
		log.Fatalf("autark8s-dev-engined: %v", err)
	}
	e := engine.New(store, protocol.NewNetClient(protocol.NetSocket), engine.NewSysfs(), servers)
	if err := engine.Serve(ctx, listener, engine.NewHandler(e), engine.DefaultLimits); err != nil {
		log.Printf("autark8s-dev-engined: %v", err)
		os.Exit(1)
	}
}

// systemdListener takes the one socket systemd passes to a socket-activated service.
func systemdListener() (net.Listener, error) {
	pid, _ := strconv.Atoi(os.Getenv("LISTEN_PID"))
	if pid != os.Getpid() || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errors.New("not started by systemd with one socket (autark8s-dev-engined.socket)")
	}
	file := os.NewFile(3, "autark8s-dev-engined.socket")
	defer file.Close()
	return net.FileListener(file)
}
