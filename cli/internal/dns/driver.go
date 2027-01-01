// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Driver is one provider's ADI driver, run over exec from the project's PATH.
type Driver struct {
	// Provider is the provider's name in the project.
	Provider string
	// Name is the <driver> of autark8s-dns-<driver>, and Version the driver version it answers with.
	Name, Version string
	// Path is the executable's file.
	Path string
	// Chosen says that Install chose the version, which the project did not pin.
	Chosen bool

	protocols, capabilities []string

	client  adiv1.DriverClient
	account *adiv1.Provider
}

// Executable is the name of a driver's executable.
func Executable(driver string) string { return "autark8s-dns-" + driver }

// Open is Find and Use. It reaches no provider and reads no credentials.
func Open(ctx context.Context, env tool.Env, provider string, p project.DNSProvider) (*Driver, error) {
	d, err := Find(ctx, env, provider, p.Driver)
	if err != nil {
		return nil, err
	}
	return d, d.Use(ctx, p.Settings)
}

// Find finds the provider's driver on the project's PATH and reads its version. What the driver takes can be asked of it then; the
// rest needs Use.
func Find(ctx context.Context, env tool.Env, provider, driver string) (*Driver, error) {
	name := Executable(driver)
	path := env.Path(name)
	if path == name {
		return nil, fmt.Errorf("dns.providers.%s: %s is not installed: pin it in mise.toml and run `mise install`", provider, name)
	}
	d := &Driver{Provider: provider, Name: driver, Path: path, client: adiv1.NewDriverClient(client.ExecBy(env.Run, path))}
	version, err := d.client.Version(ctx, &adiv1.VersionRequest{})
	if err != nil {
		return nil, fmt.Errorf("%s version: %w", name, err)
	}
	if version.GetDriver() != driver {
		return nil, fmt.Errorf("%s says it is the driver %q", name, version.GetDriver())
	}
	d.Version, d.protocols = version.GetDriverVersion(), version.GetProtocols()
	if !slices.Contains(d.protocols, sdk.Protocol) {
		return nil, fmt.Errorf("%s speaks ADI %v, and autark8s speaks %s: pin a version of it that speaks %s", name, d.protocols, sdk.Protocol, sdk.Protocol)
	}
	return d, nil
}

// Use gives the driver the provider's settings, and reads the capabilities it has with them.
func (d *Driver) Use(ctx context.Context, settings map[string]any) error {
	given, err := structpb.NewStruct(settings)
	if err != nil {
		return fmt.Errorf("dns.providers.%s.settings: %w", d.Provider, err)
	}
	d.account = &adiv1.Provider{Settings: given}
	caps, err := d.client.Capabilities(ctx, &adiv1.CapabilitiesRequest{Provider: d.account})
	if err != nil {
		return fmt.Errorf("%s capabilities: %w", Executable(d.Name), err)
	}
	d.capabilities = caps.GetCapabilities()
	return nil
}

// ErrNoZones is a driver that can't make zones.
var ErrNoZones = errors.New("can't make zones")

// CheckMakesZones refuses a provider whose driver can't make zones, which a zone with a parent needs.
func CheckMakesZones(ctx context.Context, env tool.Env, provider string, p project.DNSProvider) error {
	d, err := Open(ctx, env, provider, p)
	if err != nil {
		return err
	}
	if !d.Has(sdk.Zones) {
		return fmt.Errorf("the driver of %s %w", provider, ErrNoZones)
	}
	return nil
}

// Capabilities are those the driver declares with the provider's settings.
func (d *Driver) Capabilities() []string { return slices.Clone(d.capabilities) }

// Has says the driver declares the capability with the provider's settings.
func (d *Driver) Has(capability string) bool { return slices.Contains(d.capabilities, capability) }

// Login gives the driver the provider's credentials, which every later call passes it on stdin.
func (d *Driver) Login(credentials map[string]string) {
	d.account = &adiv1.Provider{Settings: d.account.GetSettings(), Credentials: credentials}
}

// retryLimit is how long a call that fails with a retryable error is sent again.
const retryLimit = 3 * time.Minute

// call runs one operation, sending it again while it fails with a retryable error, and names the operation in its error.
func call[T any](ctx context.Context, d *Driver, operation, zone string, run func() (T, error)) (T, error) {
	deadline, wait := time.Now().Add(retryLimit), time.Second
	for {
		result, err := run()
		if err == nil {
			return result, nil
		}
		var e *sdk.Error
		if !errors.As(err, &e) || !e.Retryable || time.Now().Add(wait).After(deadline) {
			return result, fmt.Errorf("%s %s %s at %s: %w", Executable(d.Name), operation, zone, d.Provider, err)
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(wait):
		}
		wait = min(2*wait, 20*time.Second)
	}
}

// Records lists a zone's sets.
func (d *Driver) Records(ctx context.Context, zone string) ([]*adiv1.RecordSet, error) {
	r, err := call(ctx, d, "records-list", zone, func() (*adiv1.RecordsListResponse, error) {
		return d.client.RecordsList(ctx, &adiv1.RecordsListRequest{Provider: d.account, Zone: zone})
	})
	return r.GetRecords(), err
}

// Apply makes changes in a zone, at most sdk.MaxChanges a batch.
func (d *Driver) Apply(ctx context.Context, zone string, changes []*adiv1.Change) error {
	for batch := range slices.Chunk(changes, sdk.MaxChanges) {
		if _, err := call(ctx, d, "records-apply", zone, func() (*adiv1.RecordsApplyResponse, error) {
			return d.client.RecordsApply(ctx, &adiv1.RecordsApplyRequest{Provider: d.account, Zone: zone, Changes: batch})
		}); err != nil {
			return err
		}
	}
	return nil
}

// Zone gives a zone's name servers, or nil when the zone does not exist.
func (d *Driver) Zone(ctx context.Context, zone string) (*adiv1.Zone, error) {
	r, err := call(ctx, d, "zone-get", zone, func() (*adiv1.ZoneGetResponse, error) {
		return d.client.ZoneGet(ctx, &adiv1.ZoneGetRequest{Provider: d.account, Zone: zone})
	})
	if notFound(err) {
		return nil, nil
	}
	return r.GetZone(), err
}

// EnsureZone makes a zone, or gives the one that exists.
func (d *Driver) EnsureZone(ctx context.Context, zone string) (*adiv1.Zone, bool, error) {
	r, err := call(ctx, d, "zone-ensure", zone, func() (*adiv1.ZoneEnsureResponse, error) {
		return d.client.ZoneEnsure(ctx, &adiv1.ZoneEnsureRequest{Provider: d.account, Zone: zone})
	})
	return r.GetZone(), r.GetCreated(), err
}

// Grants gives all principals holding a writer grant on the zone.
func (d *Driver) Grants(ctx context.Context, zone string) ([]string, error) {
	r, err := call(ctx, d, "writer-grant-list", zone, func() (*adiv1.WriterGrantListResponse, error) {
		return d.client.WriterGrantList(ctx, &adiv1.WriterGrantListRequest{Provider: d.account, Zone: zone})
	})
	var principals []string
	for _, g := range r.GetGrants() {
		principals = append(principals, g.GetPrincipal())
	}
	return principals, err
}

// Grant lets a principal write a zone.
func (d *Driver) Grant(ctx context.Context, zone, principal string) error {
	_, err := call(ctx, d, "writer-grant", zone, func() (*adiv1.WriterGrantResponse, error) {
		return d.client.WriterGrant(ctx, &adiv1.WriterGrantRequest{Provider: d.account, Zone: zone, Principal: principal})
	})
	return err
}

// notFound says the error is a driver's not-found.
func notFound(err error) bool {
	var e *sdk.Error
	return errors.As(err, &e) && e.Code == sdk.NotFound
}

// denied says the error is a driver's permission-denied.
func denied(err error) bool {
	var e *sdk.Error
	return errors.As(err, &e) && e.Code == sdk.PermissionDenied
}

// openAll opens the driver of each provider the cluster names, by provider. It reads no credentials.
func openAll(ctx context.Context, env tool.Env, d project.DNS, c topology.Cluster) (map[string]*Driver, error) {
	names := map[string]bool{}
	if d.Infra.Zone != "" && d.Infra.Provider != "" {
		names[d.Infra.Provider] = true
	}
	for _, zone := range c.DNS.AppZones {
		z := d.Zones[zone]
		names[z.Provider] = true
		if z.Parent != "" {
			names[d.Zones[z.Parent].Provider] = true
		}
	}
	for p := range c.DNS.Writers {
		names[p] = true
	}
	drivers := map[string]*Driver{}
	open := func(name string) error {
		p, ok := d.Providers[name]
		if !ok || drivers[name] != nil {
			return nil
		}
		driver, err := Open(ctx, env, name, p)
		if err != nil {
			return err
		}
		drivers[name] = driver
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if err := open(name); err != nil {
			return nil, err
		}
	}
	// The parent of the zone of the domain is written only when sync can make that zone.
	if parent := d.Infra.Parent; parent != "" && drivers[d.Infra.Provider] != nil && drivers[d.Infra.Provider].Has(sdk.Zones) {
		if err := open(d.Zones[parent].Provider); err != nil {
			return nil, err
		}
	}
	return drivers, nil
}

// loginAll gives each driver its provider's credentials, decrypted from the project's files into memory.
func loginAll(ctx context.Context, env tool.Env, d project.DNS, drivers map[string]*Driver) error {
	for _, name := range slices.Sorted(maps.Keys(drivers)) {
		credentials, err := secrets.Values(ctx, env, d.Providers[name].Credentials)
		if err != nil {
			return err
		}
		drivers[name].Login(credentials)
	}
	return nil
}
