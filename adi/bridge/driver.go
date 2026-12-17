// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"google.golang.org/grpc"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
)

// startTimeout bounds how long a driver takes to serve its socket.
const startTimeout = 10 * time.Second

// driver is a driver's executable, run once for each operation, or kept running when it offers gRPC.
type driver struct {
	// ctx ends the running driver.
	ctx        context.Context
	executable string
	// socket is empty for a driver without gRPC.
	socket string

	mu     sync.Mutex
	conn   *grpc.ClientConn
	exited chan struct{}
}

// findDriver finds autark8s-dns-<name> on PATH and asks it what it speaks. Sockets go in the folder sockets.
func findDriver(ctx context.Context, name, sockets string) (*driver, error) {
	executable, err := exec.LookPath("autark8s-dns-" + name)
	if err != nil {
		return nil, err
	}
	asking, cancel := context.WithTimeout(ctx, sdk.TimeLimit("version"))
	defer cancel()
	version, err := adiv1.NewDriverClient(client.Exec(executable)).Version(asking, &adiv1.VersionRequest{})
	if err != nil {
		return nil, err
	}
	if !slices.Contains(version.GetProtocols(), sdk.Protocol) {
		return nil, fmt.Errorf("%s speaks ADI %v, not %s", executable, version.GetProtocols(), sdk.Protocol)
	}
	d := &driver{ctx: ctx, executable: executable}
	if slices.Contains(version.GetTransports(), "grpc") {
		d.socket = filepath.Join(sockets, name+".sock")
	}
	slog.Info("driver found", "driver", version.GetDriver(), "version", version.GetDriverVersion(), "grpc", d.socket != "")
	return d, nil
}

// client gives a client of the driver, and starts the driver again when it has exited.
func (d *driver) client(ctx context.Context) (adiv1.DriverClient, error) {
	if d.socket == "" {
		return adiv1.NewDriverClient(client.Exec(d.executable)), nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil {
		select {
		case <-d.exited:
			_ = d.conn.Close()
			d.conn = nil
		default:
			return adiv1.NewDriverClient(d.conn), nil
		}
	}
	exited, err := d.start(ctx)
	if err != nil {
		return nil, sdk.Errorf(sdk.Unavailable, "starting %s: %v", d.executable, err)
	}
	conn, err := client.Dial(d.socket)
	if err != nil {
		return nil, err
	}
	d.conn, d.exited = conn, exited
	return adiv1.NewDriverClient(conn), nil
}

// start runs the driver's `serve` and returns once its socket answers. The channel closes when the driver exits.
func (d *driver) start(ctx context.Context) (chan struct{}, error) {
	running, stop := context.WithCancel(d.ctx)
	command := exec.CommandContext(running, d.executable, "serve", "--socket", d.socket)
	command.Stdout, command.Stderr = os.Stderr, os.Stderr
	command.Cancel = func() error { return command.Process.Signal(syscall.SIGTERM) }
	command.WaitDelay = startTimeout
	if err := command.Start(); err != nil {
		stop()
		return nil, err
	}
	exited := make(chan struct{})
	go func() {
		err := command.Wait()
		stop()
		if d.ctx.Err() == nil {
			slog.Error("driver exited", "driver", d.executable, "error", err)
		}
		close(exited)
	}()
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	for {
		if conn, err := (&net.Dialer{}).DialContext(ctx, "unix", d.socket); err == nil {
			_ = conn.Close()
			return exited, nil
		}
		select {
		case <-exited:
			return nil, fmt.Errorf("it exited before it served its socket")
		case <-ctx.Done():
			stop()
			<-exited
			return nil, fmt.Errorf("it did not serve its socket in time")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
