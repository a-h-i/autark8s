// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dev-netd is the dev platform's network daemon. systemd starts it with its socket, and it exits when idle.
package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"github.com/a-h-i/autark8s/dev-platform/internal/netd"
	"github.com/a-h-i/autark8s/dev-platform/internal/serve"
)

func main() {
	log.SetFlags(0)
	listener, err := serve.SystemdListener("autark8s-dev-netd.socket")
	if err != nil {
		log.Fatalf("autark8s-dev-netd: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	handler := netd.NewHandler(netd.NewManager(netd.NewLinux()))
	if err := netd.Serve(ctx, listener, handler, netd.DefaultLimits); err != nil {
		log.Fatalf("autark8s-dev-netd: %v", err)
	}
}
