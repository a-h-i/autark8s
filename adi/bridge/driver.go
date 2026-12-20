// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// startWait bounds how long the bridge, when it starts, waits for its drivers' first answers.
const startWait = 20 * time.Second

// socketOf is the socket the driver of a provider serves: in a folder of its own under sockets, which only that driver's
// container and the bridge mount, so no other driver can replace it.
func socketOf(sockets, provider string) string { return filepath.Join(sockets, provider, "adi.sock") }

// check asks the provider's driver for its version: Unavailable when it doesn't answer, Unsupported when it is another
// driver or speaks another protocol.
func (p *provider) check(ctx context.Context) (*adiv1.VersionResponse, error) {
	version, err := p.driver.Version(ctx, &adiv1.VersionRequest{})
	switch {
	case err != nil:
		return nil, sdk.Errorf(sdk.Unavailable, "no driver answered on %s: %v", p.socket, err)
	case version.GetDriver() != p.wantDriver:
		return nil, sdk.Errorf(sdk.Unsupported, "%s is served by the driver %s, not %s", p.socket, version.GetDriver(), p.wantDriver)
	case !slices.Contains(version.GetProtocols(), sdk.Protocol):
		return nil, sdk.Errorf(sdk.Unsupported, "the driver %s speaks ADI %v, not %s", p.wantDriver, version.GetProtocols(), sdk.Protocol)
	}
	return version, nil
}

// ensureChecked checks the provider's driver until it has once answered as the provider's driver.
func (p *provider) ensureChecked(ctx context.Context) error {
	if p.checked.Load() {
		return nil
	}
	version, err := p.check(ctx)
	if err != nil {
		return err
	}
	p.checked.Store(true)
	slog.Info("driver found", "provider", p.name, "driver", p.wantDriver, "version", version.GetDriverVersion())
	return nil
}

// checkAll runs a check of every provider at once, each within timeout, and gives each one's error, or nil.
func checkAll(ctx context.Context, providers map[string]*provider, timeout time.Duration, check func(*provider, context.Context) error) map[string]error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type result struct {
		name string
		err  error
	}
	results := make(chan result, len(providers))
	for name, p := range providers {
		go func() { results <- result{name, check(p, ctx)} }()
	}
	errs := map[string]error{}
	for range providers {
		r := <-results
		errs[r.name] = r.err
	}
	return errs
}
