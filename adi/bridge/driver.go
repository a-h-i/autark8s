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

// startWait bounds how long the bridge, when it starts, waits for a driver's first answer: less than the 30 seconds
// after which a failing liveness probe restarts it.
const startWait = 20 * time.Second

// socketOf is the socket the driver of a provider serves, in the folder sockets.
func socketOf(sockets, provider string) string { return filepath.Join(sockets, provider+".sock") }

// dialDriver reaches the driver that serves a provider on its socket, and checks that it is wantDriver.
func dialDriver(ctx context.Context, provider, wantDriver, sockets string) (_ adiv1.DriverClient, err error) {
	socket := socketOf(sockets, provider)
	conn, err := client.Dial(socket)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = conn.Close()
		}
	}()
	d := adiv1.NewDriverClient(waitingConn{conn})
	asking, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()
	version, err := d.Version(asking, &adiv1.VersionRequest{})
	switch {
	case err != nil:
		return nil, fmt.Errorf("provider %s: no driver answered on %s: %w", provider, socket, err)
	case version.GetDriver() != wantDriver:
		return nil, fmt.Errorf("provider %s: %s is served by the driver %s, not %s", provider, socket, version.GetDriver(), wantDriver)
	case !slices.Contains(version.GetProtocols(), sdk.Protocol):
		return nil, fmt.Errorf("provider %s: the driver %s speaks ADI %v, not %s", provider, wantDriver, version.GetProtocols(), sdk.Protocol)
	}
	slog.Info("driver found", "provider", provider, "driver", wantDriver, "version", version.GetDriverVersion())
	return d, nil
}

// waitingConn has each call wait, within its time limit, for a driver that restarts.
type waitingConn struct{ *grpc.ClientConn }

func (c waitingConn) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	return c.ClientConn.Invoke(ctx, method, request, reply, append(options, grpc.WaitForReady(true))...)
}
