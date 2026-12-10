// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dev-netd is the dev platform's network daemon. systemd starts it with its socket, and it exits when idle.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/netd"
)

// idle is how long the daemon stays after its last connection closes.
const idle = 5 * time.Second

func main() {
	log.SetFlags(0)
	listener, err := systemdListener()
	if err != nil {
		log.Fatalf("autark8s-dev-netd: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	handler := netd.NewHandler(netd.NewManager(netd.NewLinux()))
	if err := netd.Serve(ctx, listener, handler, idle); err != nil {
		log.Fatalf("autark8s-dev-netd: %v", err)
	}
}

// systemdListener takes the one socket systemd passes to a socket-activated service.
func systemdListener() (net.Listener, error) {
	pid, _ := strconv.Atoi(os.Getenv("LISTEN_PID"))
	if pid != os.Getpid() || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errors.New("not started by systemd with one socket (autark8s-dev-netd.socket)")
	}
	file := os.NewFile(3, "autark8s-dev-netd.socket")
	defer file.Close()
	return net.FileListener(file)
}
