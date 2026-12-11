// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"context"
	"net/http"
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
