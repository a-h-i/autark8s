// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"errors"
	"io/fs"
	"net"
	"syscall"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// fromNetworkDaemon turns a failed request to the network daemon into an error that says what to do next.
func fromNetworkDaemon(err error) error {
	if err == nil {
		return nil
	}
	var answer *protocol.Error
	if errors.As(err, &answer) {
		return fail(answer.Code, "the network daemon: %s", answer.Message)
	}
	if !isDialError(err) {
		return fail(protocol.CodeInternal, "the network daemon: %v", err)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fail(protocol.CodeUnsupported,
			"the network daemon is not installed: %s does not exist. Install it as dev-platform/README.md says", protocol.NetSocket)
	case errors.Is(err, fs.ErrPermission):
		return fail(protocol.CodeRefused,
			"you may not open %s: join the group autark8s-dev (sudo usermod -aG autark8s-dev $USER), then log out of every session and back in, so that your systemd user session has the group",
			protocol.NetSocket)
	case errors.Is(err, syscall.ECONNREFUSED):
		return fail(protocol.CodeUnsupported,
			"the network daemon's socket %s refuses connections: see systemctl status autark8s-dev-netd.socket", protocol.NetSocket)
	default:
		return fail(protocol.CodeUnsupported, "the network daemon cannot be reached: %v", err)
	}
}

// madeNothing says whether the network daemon cannot have made anything for a failed request: it was never reached,
// or it refused the request before it changed the workstation.
func madeNothing(err error) bool {
	var answer *protocol.Error
	if errors.As(err, &answer) {
		return answer.Code != protocol.CodeInternal
	}
	return isDialError(err)
}

func isDialError(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}
