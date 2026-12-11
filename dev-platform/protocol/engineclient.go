// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"context"
	"net/http"
	"net/url"
)

// EngineClient sends the engine's requests. A failed request returns an *Error when the engine answered.
type EngineClient struct {
	// socket carries the requests: the same JSON over HTTP on a Unix domain socket as the network daemon's.
	socket *NetClient
}

// NewEngineClient returns a client of the engine on a Unix domain socket.
func NewEngineClient(socket string) *EngineClient {
	return &EngineClient{socket: NewNetClient(socket)}
}

// Version reads the engine's protocol version and build.
func (c *EngineClient) Version(ctx context.Context) (Version, error) {
	var out Version
	return out, c.socket.do(ctx, http.MethodGet, VersionPath, nil, &out)
}

// CreateNamespace records a namespace and makes its network, or finishes one that already holds every gateway named.
func (c *EngineClient) CreateNamespace(ctx context.Context, name string, spec NamespaceSpec) (Namespace, error) {
	var out Namespace
	return out, c.socket.do(ctx, http.MethodPut, NamespacePath(name), spec, &out)
}

// Namespaces lists every namespace.
func (c *EngineClient) Namespaces(ctx context.Context) ([]Namespace, error) {
	var out NamespaceList
	return out.Namespaces, c.socket.do(ctx, http.MethodGet, NamespacesPath, nil, &out)
}

// Namespace reads one namespace.
func (c *EngineClient) Namespace(ctx context.Context, name string) (Namespace, error) {
	var out Namespace
	return out, c.socket.do(ctx, http.MethodGet, NamespacePath(name), nil, &out)
}

// RemoveNamespace removes a namespace's network, then its record.
func (c *EngineClient) RemoveNamespace(ctx context.Context, name string) error {
	return c.socket.do(ctx, http.MethodDelete, NamespacePath(name), nil, nil)
}

// MakeNetwork makes a namespace's network again from its record, as after a restart of the workstation.
func (c *EngineClient) MakeNetwork(ctx context.Context, name string) (Namespace, error) {
	var out Namespace
	return out, c.socket.do(ctx, http.MethodPut, NamespaceNetworkPath(name), nil, &out)
}

// CreateServer records a server, makes its drives, firmware variables, seed drive and uplink, and starts it; a server
// its namespace already holds by name with the same spec is finished when its creation was cut off, and started.
func (c *EngineClient) CreateServer(ctx context.Context, spec ServerSpec) (Server, error) {
	var out Server
	return out, c.socket.do(ctx, http.MethodPost, ServersPath, spec, &out)
}

// Servers lists every server, or with a namespace named, that namespace's.
func (c *EngineClient) Servers(ctx context.Context, namespace string) ([]Server, error) {
	var out ServerList
	path := ServersPath
	if namespace != "" {
		path += "?namespace=" + url.QueryEscape(namespace)
	}
	return out.Servers, c.socket.do(ctx, http.MethodGet, path, nil, &out)
}

// Server reads one server.
func (c *EngineClient) Server(ctx context.Context, id string) (Server, error) {
	var out Server
	return out, c.socket.do(ctx, http.MethodGet, ServerPath(id), nil, &out)
}

// StartServer starts a server's VM; one that runs is left running.
func (c *EngineClient) StartServer(ctx context.Context, id string) (Server, error) {
	var out Server
	return out, c.socket.do(ctx, http.MethodPost, ServerStartPath(id), nil, &out)
}

// StopServer asks a server's guest to shut down, and cuts its power when it has not within the engine's limit.
func (c *EngineClient) StopServer(ctx context.Context, id string) (Server, error) {
	var out Server
	return out, c.socket.do(ctx, http.MethodPost, ServerStopPath(id), nil, &out)
}

// ResetServer resets a running server's VM without asking its guest, as a provider's hardware reset does.
func (c *EngineClient) ResetServer(ctx context.Context, id string) (Server, error) {
	var out Server
	return out, c.socket.do(ctx, http.MethodPost, ServerResetPath(id), nil, &out)
}

// RemoveServer stops a server's VM and removes its unit, files, uplink and record.
func (c *EngineClient) RemoveServer(ctx context.Context, id string) error {
	return c.socket.do(ctx, http.MethodDelete, ServerPath(id), nil, nil)
}

// CreateVSwitch records a vSwitch and has the network daemon make it; a vSwitch its namespace already holds on the
// VLAN ID with the same name and gateways is answered, and finished when its creation was cut off.
func (c *EngineClient) CreateVSwitch(ctx context.Context, spec ProviderVSwitchSpec) (ProviderVSwitch, error) {
	var out ProviderVSwitch
	return out, c.socket.do(ctx, http.MethodPost, ProviderVSwitchesPath, spec, &out)
}

// VSwitches lists every vSwitch, or with a namespace named, that namespace's.
func (c *EngineClient) VSwitches(ctx context.Context, namespace string) ([]ProviderVSwitch, error) {
	var out ProviderVSwitchList
	path := ProviderVSwitchesPath
	if namespace != "" {
		path += "?namespace=" + url.QueryEscape(namespace)
	}
	return out.VSwitches, c.socket.do(ctx, http.MethodGet, path, nil, &out)
}

// VSwitch reads one vSwitch.
func (c *EngineClient) VSwitch(ctx context.Context, id string) (ProviderVSwitch, error) {
	var out ProviderVSwitch
	return out, c.socket.do(ctx, http.MethodGet, ProviderVSwitchPath(id), nil, &out)
}

// RemoveVSwitch detaches a vSwitch's servers and removes it, then its record.
func (c *EngineClient) RemoveVSwitch(ctx context.Context, id string) error {
	return c.socket.do(ctx, http.MethodDelete, ProviderVSwitchPath(id), nil, nil)
}

// Attach attaches a server to a vSwitch of its namespace, and answers the vSwitch.
func (c *EngineClient) Attach(ctx context.Context, vswitch, server string) (ProviderVSwitch, error) {
	var out ProviderVSwitch
	return out, c.socket.do(ctx, http.MethodPut, AttachedServerPath(vswitch, server), nil, &out)
}

// Detach detaches a server from a vSwitch, and answers the vSwitch.
func (c *EngineClient) Detach(ctx context.Context, vswitch, server string) (ProviderVSwitch, error) {
	var out ProviderVSwitch
	return out, c.socket.do(ctx, http.MethodDelete, AttachedServerPath(vswitch, server), nil, &out)
}
