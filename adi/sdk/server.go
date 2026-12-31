// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk

import (
	"context"
	"crypto/sha256"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// Protocol is the baseline ADI version clients require.
const Protocol = "1.0"

// LatestProtocol is the newest version, which a driver with a Description speaks.
const LatestProtocol = "1.2"

// TimeLimit is how long an operation of the exec transport's name may take.
func TimeLimit(operation string) time.Duration {
	switch operation {
	case "version", "describe", "capabilities", "records-apply":
		return 10 * time.Second
	}
	return time.Minute
}

// maxOpen bounds the providers a long-running driver keeps open, so rotated credentials don't pile up.
const maxOpen = 32

// NewServer answers the schema's operations for a driver, as both transports do. Every error it gives is an *Error.
func NewServer(driver Driver) adiv1.DriverServer {
	return &server{driver: driver, open: map[[sha256.Size]byte]Provider{}}
}

type server struct {
	adiv1.UnimplementedDriverServer
	driver Driver

	mu   sync.Mutex
	open map[[sha256.Size]byte]Provider
}

// provider opens the account a request names, or takes the open one.
func (s *server) provider(ctx context.Context, p *adiv1.Provider) (Provider, error) {
	key, err := proto.MarshalOptions{Deterministic: true}.Marshal(p)
	if err != nil {
		return nil, Errorf(InvalidArgument, "the provider can't be read")
	}
	sum := sha256.Sum256(key)
	if opened, ok := s.opened(sum); ok {
		return opened, nil
	}
	// Outside the lock: a login that takes long holds no other account up. Two calls at once can both open one.
	provider, err := s.driver.Open(ctx, p.GetSettings().AsMap(), p.GetCredentials())
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.open) >= maxOpen {
		clear(s.open)
	}
	s.open[sum] = provider
	return provider, nil
}

func (s *server) opened(sum [sha256.Size]byte) (Provider, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	provider, ok := s.open[sum]
	return provider, ok
}

// on runs an operation, within its time limit, on the zone and provider a request names. A capability that is not empty
// must be declared.
func (s *server) on(ctx context.Context, operation string, p *adiv1.Provider, capability, zone string, run func(ctx context.Context, provider Provider, zone string) error) error {
	ctx, cancel := context.WithTimeout(ctx, TimeLimit(operation))
	defer cancel()
	if capability != "" {
		declared, err := s.driver.Capabilities(p.GetSettings().AsMap())
		if err != nil {
			return AsError(err)
		}
		if !slices.Contains(declared, capability) {
			return undeclared(capability)
		}
	}
	zone, err := canonicalName(zone)
	if err != nil {
		return err
	}
	provider, err := s.provider(ctx, p)
	if err != nil {
		return AsError(err)
	}
	if err := run(ctx, provider, zone); err != nil {
		return AsError(err)
	}
	return nil
}

func (s *server) Version(context.Context, *adiv1.VersionRequest) (*adiv1.VersionResponse, error) {
	protocols := []string{Protocol, "1.1"}
	if s.driver.Description != nil {
		protocols = append(protocols, LatestProtocol)
	}
	return &adiv1.VersionResponse{
		Driver:        s.driver.Name,
		DriverVersion: s.driver.Version,
		Protocols:     protocols,
		Transports:    []string{"exec", "grpc"},
	}, nil
}

func (s *server) Describe(context.Context, *adiv1.DescribeRequest) (*adiv1.DescribeResponse, error) {
	if s.driver.Description == nil {
		return nil, Errorf(Unsupported, "the driver does not describe its settings and credentials")
	}
	return s.driver.Description, nil
}

func (s *server) Capabilities(_ context.Context, r *adiv1.CapabilitiesRequest) (*adiv1.CapabilitiesResponse, error) {
	declared, err := s.driver.Capabilities(r.GetProvider().GetSettings().AsMap())
	if err != nil {
		return nil, AsError(err)
	}
	return &adiv1.CapabilitiesResponse{Capabilities: declared}, nil
}

func (s *server) RecordsList(ctx context.Context, r *adiv1.RecordsListRequest) (*adiv1.RecordsListResponse, error) {
	response := &adiv1.RecordsListResponse{}
	return response, s.on(ctx, "records-list", r.GetProvider(), "", r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		sets, err := p.Records(ctx, zone)
		response.Records = listedSets(zone, sets)
		return err
	})
}

func (s *server) RecordsApply(ctx context.Context, r *adiv1.RecordsApplyRequest) (*adiv1.RecordsApplyResponse, error) {
	return &adiv1.RecordsApplyResponse{}, s.on(ctx, "records-apply", r.GetProvider(), "", r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		changes, err := canonicalChanges(zone, r.GetChanges())
		if err != nil || len(changes) == 0 {
			return err
		}
		return p.Apply(ctx, zone, changes)
	})
}

func (s *server) ZoneGet(ctx context.Context, r *adiv1.ZoneGetRequest) (*adiv1.ZoneGetResponse, error) {
	response := &adiv1.ZoneGetResponse{}
	return response, s.on(ctx, "zone-get", r.GetProvider(), Zones, r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		found, err := p.Zone(ctx, zone)
		response.Zone = canonicalZone(found)
		return err
	})
}

func (s *server) ZoneEnsure(ctx context.Context, r *adiv1.ZoneEnsureRequest) (*adiv1.ZoneEnsureResponse, error) {
	response := &adiv1.ZoneEnsureResponse{}
	return response, s.on(ctx, "zone-ensure", r.GetProvider(), Zones, r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		made, created, err := p.EnsureZone(ctx, zone)
		response.Zone, response.Created = canonicalZone(made), created
		return err
	})
}

func (s *server) ZoneDelete(ctx context.Context, r *adiv1.ZoneDeleteRequest) (*adiv1.ZoneDeleteResponse, error) {
	return &adiv1.ZoneDeleteResponse{}, s.on(ctx, "zone-delete", r.GetProvider(), Zones, r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		return p.DeleteZone(ctx, zone)
	})
}

func (s *server) WriterList(context.Context, *adiv1.WriterListRequest) (*adiv1.WriterListResponse, error) {
	return nil, undeclared(Writers)
}

func (s *server) WriterEnsure(context.Context, *adiv1.WriterEnsureRequest) (*adiv1.WriterEnsureResponse, error) {
	return nil, undeclared(Writers)
}

func (s *server) WriterDelete(context.Context, *adiv1.WriterDeleteRequest) (*adiv1.WriterDeleteResponse, error) {
	return nil, undeclared(Writers)
}

func (s *server) WriterGrantList(ctx context.Context, r *adiv1.WriterGrantListRequest) (*adiv1.WriterGrantListResponse, error) {
	response := &adiv1.WriterGrantListResponse{}
	return response, s.on(ctx, "writer-grant-list", r.GetProvider(), WriterGrants, r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		grants, err := p.Grants(ctx, zone)
		slices.SortFunc(grants, func(a, b *adiv1.Grant) int { return strings.Compare(a.GetPrincipal(), b.GetPrincipal()) })
		response.Grants = grants
		return err
	})
}

func (s *server) WriterGrant(ctx context.Context, r *adiv1.WriterGrantRequest) (*adiv1.WriterGrantResponse, error) {
	return &adiv1.WriterGrantResponse{}, s.on(ctx, "writer-grant", r.GetProvider(), WriterGrants, r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		if r.GetPrincipal() == "" {
			return Errorf(InvalidArgument, "the request names no principal")
		}
		return p.Grant(ctx, zone, r.GetPrincipal())
	})
}

func (s *server) WriterRevoke(ctx context.Context, r *adiv1.WriterRevokeRequest) (*adiv1.WriterRevokeResponse, error) {
	return &adiv1.WriterRevokeResponse{}, s.on(ctx, "writer-revoke", r.GetProvider(), WriterGrants, r.GetZone(), func(ctx context.Context, p Provider, zone string) error {
		if r.GetPrincipal() == "" {
			return Errorf(InvalidArgument, "the request names no principal")
		}
		return p.Revoke(ctx, zone, r.GetPrincipal())
	})
}

func canonicalZone(zone *adiv1.Zone) *adiv1.Zone {
	if zone == nil {
		return nil
	}
	servers := make([]string, 0, len(zone.GetNameServers()))
	for _, server := range zone.GetNameServers() {
		servers = append(servers, lowerName(server))
	}
	slices.Sort(servers)
	return &adiv1.Zone{Name: lowerName(zone.GetName()), NameServers: servers}
}
