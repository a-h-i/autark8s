// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"context"
	"net/http"
	"os"
)

// NetClient sends the network daemon's requests; a failure is an *Error when it answered, a *DialError when unreached.
type NetClient struct {
	socket socket
}

// NewNetClient returns a client of the network daemon on a Unix domain socket.
func NewNetClient(socket string) *NetClient {
	return &NetClient{socket: newSocket(socket)}
}

// MakeLink has the daemon make the link between the workstation and a namespace's network namespace, which the caller's
// user owns, and puts its other end there; repeated, it sets the link's gateways and resolver.
func (c *NetClient) MakeLink(ctx context.Context, namespace string, netns *os.File, spec LinkSpec) (Link, error) {
	var out Link
	return out, c.socket.passing(netns).do(ctx, http.MethodPut, LinkPath(namespace), spec, &out)
}

// RemoveLink removes a namespace's link; one that is not there is removed.
func (c *NetClient) RemoveLink(ctx context.Context, namespace string) error {
	return c.socket.do(ctx, http.MethodDelete, LinkPath(namespace), nil, nil)
}

// MakeRoot has the daemon make a root for the caller, in place of the caller's last one, sign an intermediate for the
// key with it, and put the root in the workstation's system trust store.
func (c *NetClient) MakeRoot(ctx context.Context, spec TrustedRootSpec) (TrustedRoot, error) {
	var out TrustedRoot
	return out, c.socket.do(ctx, http.MethodPut, TrustedRootPath, spec, &out)
}

// TrustedRoot answers the caller's root in the workstation's system trust store; without one it is not found.
func (c *NetClient) TrustedRoot(ctx context.Context) (TrustedRoot, error) {
	var out TrustedRoot
	return out, c.socket.do(ctx, http.MethodGet, TrustedRootPath, nil, &out)
}

// UntrustRoot takes the caller's root out of the workstation's system trust store.
func (c *NetClient) UntrustRoot(ctx context.Context) error {
	return c.socket.do(ctx, http.MethodDelete, TrustedRootPath, nil, nil)
}
