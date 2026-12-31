// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package sdk carries an ADI driver written in Go. A driver describes itself as a Driver, implements Provider and hands
// both to Main, which serves them over the exec and the gRPC transport. The schema is in proto/autark8s/adi/v1.
//
// The SDK checks each request and gives a driver names and values in the schema's form, so a driver only talks to its
// provider.
package sdk

import (
	"bytes"
	"context"
	"encoding/json"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// Capabilities a driver can declare.
const (
	Zones        = "zones"
	Writers      = "writers"
	WriterGrants = "writer-grants"
	AtomicBatch  = "atomic-batch"
)

// Driver describes a driver.
type Driver struct {
	// Name is the <driver> of autark8s-dns-<driver>.
	Name    string
	Version string
	// Description is what the driver takes, from Describe or written out. Without one it does not speak ADI 1.2.
	Description *adiv1.DescribeResponse
	// Capabilities are the optional capabilities the driver has with these settings. It reaches no provider.
	Capabilities func(settings map[string]any) ([]string, error)
	// Open makes a Provider. The SDK reuses it for later calls with the same settings and credentials, so it must not
	// keep ctx, which ends with the call.
	Open func(ctx context.Context, settings map[string]any, credentials map[string]string) (Provider, error)
}

// Provider is one account at a DNS provider. Calls can come at the same time. An error that is not an *Error reaches
// the caller as Internal. A driver that lacks a capability embeds Unimplemented.
type Provider interface {
	// Records gives every set of a zone.
	Records(ctx context.Context, zone string) ([]*adiv1.RecordSet, error)
	// Apply makes up to MaxChanges changes: the deletes first, then the rest in no order. Decide says what each one takes.
	Apply(ctx context.Context, zone string, changes []*adiv1.Change) error

	Zone(ctx context.Context, zone string) (*adiv1.Zone, error)
	EnsureZone(ctx context.Context, zone string) (made *adiv1.Zone, created bool, err error)
	DeleteZone(ctx context.Context, zone string) error

	// List each principal once if it holds a zone grant at least equal to the one WriterGrant makes, so WriterGrant would succeed without making another. Set Foreign only if the driver made none of its grants.
	Grants(ctx context.Context, zone string) ([]*adiv1.Grant, error)
	Grant(ctx context.Context, zone, principal string) error
	Revoke(ctx context.Context, zone, principal string) error
}

// Unimplemented answers the operations of every optional capability with Unsupported.
type Unimplemented struct{}

func (Unimplemented) Zone(context.Context, string) (*adiv1.Zone, error) {
	return nil, undeclared(Zones)
}

func (Unimplemented) EnsureZone(context.Context, string) (*adiv1.Zone, bool, error) {
	return nil, false, undeclared(Zones)
}

func (Unimplemented) DeleteZone(context.Context, string) error { return undeclared(Zones) }

func (Unimplemented) Grants(context.Context, string) ([]*adiv1.Grant, error) {
	return nil, undeclared(WriterGrants)
}

func (Unimplemented) Grant(context.Context, string, string) error { return undeclared(WriterGrants) }

func (Unimplemented) Revoke(context.Context, string, string) error { return undeclared(WriterGrants) }

func undeclared(capability string) error {
	return Errorf(Unsupported, "the driver does not have the capability %s with these settings", capability)
}

// Decode reads a provider's settings or credentials into a struct with json tags, and refuses a key the struct lacks.
func Decode(from, into any) error {
	text, err := json.Marshal(from)
	if err != nil {
		return Errorf(InvalidArgument, "%v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return Errorf(InvalidArgument, "%v", err)
	}
	return nil
}
