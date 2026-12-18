// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// startWait bounds how long the bridge, when it starts, waits for its drivers' first answers: less than the 30 seconds
// after which a failing liveness probe restarts it.
const startWait = 20 * time.Second

// socketOf is the socket the driver of a provider serves, in the folder sockets.
func socketOf(sockets, provider string) string { return filepath.Join(sockets, provider+".sock") }

// wrongDriver is a driver that answers but can't serve its provider: bridge.yaml or the pod is wrong.
type wrongDriver struct{ error }

// check asks the provider's driver for its version, and checks that it is the provider's driver.
func (p *provider) check(ctx context.Context) (*adiv1.VersionResponse, error) {
	version, err := p.driver.Version(ctx, &adiv1.VersionRequest{})
	switch {
	case err != nil:
		return nil, fmt.Errorf("provider %s: no driver answered on %s: %w", p.name, p.socket, err)
	case version.GetDriver() != p.wantDriver:
		return nil, wrongDriver{fmt.Errorf("provider %s: %s is served by the driver %s, not %s", p.name, p.socket, version.GetDriver(), p.wantDriver)}
	case !slices.Contains(version.GetProtocols(), sdk.Protocol):
		return nil, wrongDriver{fmt.Errorf("provider %s: the driver %s speaks ADI %v, not %s", p.name, p.wantDriver, version.GetProtocols(), sdk.Protocol)}
	}
	return version, nil
}
