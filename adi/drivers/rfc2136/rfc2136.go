// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package rfc2136 is the ADI driver for a DNS server that takes dynamic updates (RFC 2136) and gives zone transfers,
// both signed with a TSIG key.
//
// The server must let the key transfer and update the zone.
package rfc2136

import (
	"context"
	"encoding/base64"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/miekg/dns"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type settings struct {
	Server string `json:"server" help:"Host name or address of the primary DNS server"`
	Port   uint16 `json:"port" adi:"optional" help:"Port of the server; 53 when absent"`
}

type credentials struct {
	KeyName   string `json:"tsig_key_name" help:"Name of the TSIG key on the server"`
	Secret    string `json:"tsig_secret" help:"Secret of the TSIG key, in base64"`
	Algorithm string `json:"tsig_algorithm" adi:"optional" help:"hmac-sha256, hmac-sha384 or hmac-sha512; hmac-sha512 when absent"`
}

const (
	defaultPort      = 53
	defaultAlgorithm = "hmac-sha512"
)

var algorithms = []string{"hmac-sha256", "hmac-sha384", "hmac-sha512"}

// Driver is the RFC 2136 driver at a version.
func Driver(version string) sdk.Driver {
	return sdk.Driver{
		Name:         "rfc2136",
		Version:      version,
		Description:  sdk.Describe(settings{}, credentials{}, "TSIG key"),
		Capabilities: func(map[string]any) ([]string, error) { return nil, nil },
		Open:         open,
	}
}

type provider struct {
	sdk.Unimplemented
	address string
	key     key
}

func open(_ context.Context, given map[string]any, secrets map[string]string) (sdk.Provider, error) {
	s := settings{Port: defaultPort}
	if err := sdk.Decode(given, &s); err != nil {
		return nil, err
	}
	c := credentials{Algorithm: defaultAlgorithm}
	if err := sdk.Decode(secrets, &c); err != nil {
		return nil, err
	}
	for _, key := range []struct{ name, value string }{
		{"the setting server", s.Server},
		{"the credential tsig_key_name", c.KeyName},
		{"the credential tsig_secret", c.Secret},
	} {
		if key.value == "" {
			return nil, sdk.Errorf(sdk.InvalidArgument, "%s is missing", key.name)
		}
	}
	if _, err := netip.ParseAddr(s.Server); err != nil && strings.ContainsAny(s.Server, ":[]") {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the setting server is %q, not a host name or an address; a port goes in the setting port", s.Server)
	}
	if s.Port == 0 {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the setting port is 0")
	}
	if _, valid := dns.IsDomainName(c.KeyName); !valid {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credential tsig_key_name is not a DNS name")
	}
	if !slices.Contains(algorithms, c.Algorithm) {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credential tsig_algorithm is none of %s", strings.Join(algorithms, ", "))
	}
	if _, err := base64.StdEncoding.DecodeString(c.Secret); err != nil {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credential tsig_secret is not base64")
	}
	return &provider{
		address: net.JoinHostPort(s.Server, strconv.Itoa(int(s.Port))),
		key:     key{name: dns.CanonicalName(c.KeyName), algorithm: dns.Fqdn(c.Algorithm), secret: c.Secret},
	}, nil
}
