// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	"google.golang.org/grpc"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
)

// dialTimeout bounds how long the bridge waits for a driver to serve its socket when it starts.
const dialTimeout = 30 * time.Second

// SocketOf is the socket the driver of a provider serves, in the folder sockets.
func SocketOf(sockets, provider string) string { return filepath.Join(sockets, provider+".sock") }

// dialDriver reaches the driver that serves a provider on its socket, and checks that it is that provider's driver.
func dialDriver(ctx context.Context, provider, driver, sockets string) (adiv1.DriverClient, error) {
	socket := SocketOf(sockets, provider)
	conn, err := client.Dial(socket)
	if err != nil {
		return nil, err
	}
	d := adiv1.NewDriverClient(waitingConn{conn})
	asking, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	version, err := d.Version(asking, &adiv1.VersionRequest{})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("provider %s: no driver answered on %s: %w", provider, socket, err)
	}
	if version.GetDriver() != driver {
		_ = conn.Close()
		return nil, fmt.Errorf("provider %s: %s is served by the driver %s, not %s", provider, socket, version.GetDriver(), driver)
	}
	if !slices.Contains(version.GetProtocols(), sdk.Protocol) {
		_ = conn.Close()
		return nil, fmt.Errorf("provider %s: the driver %s speaks ADI %v, not %s", provider, driver, version.GetProtocols(), sdk.Protocol)
	}
	slog.Info("driver found", "provider", provider, "driver", driver, "version", version.GetDriverVersion())
	return d, nil
}

// waitingConn has each call wait, within its time limit, for a driver that restarts.
type waitingConn struct{ *grpc.ClientConn }

func (c waitingConn) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	return c.ClientConn.Invoke(ctx, method, request, reply, append(options, grpc.WaitForReady(true))...)
}
