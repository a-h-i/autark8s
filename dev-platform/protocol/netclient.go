// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
)

// NetClient sends the network daemon's requests. A failed request returns an *Error when the daemon answered.
type NetClient struct {
	http *http.Client
}

// NewNetClient returns a client of the network daemon on a Unix domain socket.
func NewNetClient(socket string) *NetClient {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true,
	}
	return &NetClient{http: &http.Client{Transport: transport}}
}

// CreateNetwork makes a network's bridge with its gateways, firewall zone and outbound NAT; repeated, it sets the gateways to the list.
func (c *NetClient) CreateNetwork(ctx context.Context, network int, spec NetworkSpec) (Network, error) {
	var out Network
	return out, c.do(ctx, http.MethodPut, NetworkPath(network), spec, &out)
}

// CreateUplink makes a host's tap on a network's bridge, owned by the caller.
func (c *NetClient) CreateUplink(ctx context.Context, network, host int) (Uplink, error) {
	var out Uplink
	return out, c.do(ctx, http.MethodPut, UplinkPath(network, host), nil, &out)
}

// CreateVSwitch makes a VLAN interface of a network's bridge with each subnet's gateway; repeated, it sets the gateways to the list.
func (c *NetClient) CreateVSwitch(ctx context.Context, network, vlan int, spec VSwitchSpec) (VSwitch, error) {
	var out VSwitch
	return out, c.do(ctx, http.MethodPut, VSwitchPath(network, vlan), spec, &out)
}

// Attach adds a vSwitch's VLAN to a host's uplink.
func (c *NetClient) Attach(ctx context.Context, network, vlan, host int) error {
	return c.do(ctx, http.MethodPut, AttachmentPath(network, vlan, host), nil, nil)
}

// Detach removes a vSwitch's VLAN from a host's uplink.
func (c *NetClient) Detach(ctx context.Context, network, vlan, host int) error {
	return c.do(ctx, http.MethodDelete, AttachmentPath(network, vlan, host), nil, nil)
}

// RouteDomain sends one domain's names to a resolver on a network's bridge.
func (c *NetClient) RouteDomain(ctx context.Context, network int, domain string, spec DomainRouteSpec) (DomainRoute, error) {
	var out DomainRoute
	return out, c.do(ctx, http.MethodPut, DomainPath(network, domain), spec, &out)
}

// RemoveUplink removes a host's tap, detached from every vSwitch; it is refused while a VM holds the tap open.
func (c *NetClient) RemoveUplink(ctx context.Context, network, host int) error {
	return c.do(ctx, http.MethodDelete, UplinkPath(network, host), nil, nil)
}

// RemoveVSwitch removes a vSwitch's VLAN interface, its gateways and every host's attachment to it.
func (c *NetClient) RemoveVSwitch(ctx context.Context, network, vlan int) error {
	return c.do(ctx, http.MethodDelete, VSwitchPath(network, vlan), nil, nil)
}

// RemoveDomain stops sending one domain's names to a network's resolver.
func (c *NetClient) RemoveDomain(ctx context.Context, network int, domain string) error {
	return c.do(ctx, http.MethodDelete, DomainPath(network, domain), nil, nil)
}

// RemoveNetwork removes a network and everything made for it.
func (c *NetClient) RemoveNetwork(ctx context.Context, network int) error {
	return c.do(ctx, http.MethodDelete, NetworkPath(network), nil, nil)
}

func (c *NetClient) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://autark8s-dev"+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var failed ErrorBody
		if json.Unmarshal(raw, &failed) == nil && failed.Error != nil {
			return failed.Error
		}
		return fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}
