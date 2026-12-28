// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Kernel reads the workstation's side of the namespaces' links, without root.
type Kernel interface {
	// Routes reads IPv4 routes from all workstation routing tables.
	Routes(context.Context) ([]iproute.Route, error)
	// Linked says whether the workstation holds the link the network daemon made for the user's namespace.
	Linked(namespace string) (bool, error)
}

// Sysfs reads the links from /sys/class/net, by the alias the network daemon gives each.
type Sysfs struct {
	Root string
	UID  uint32
}

// NewSysfs reads the links of the user running the engine.
func NewSysfs() Sysfs { return Sysfs{Root: "/sys/class/net", UID: uint32(os.Getuid())} }

func (s Sysfs) Routes(ctx context.Context) ([]iproute.Route, error) {
	return (iproute.Tools{Exec: iproute.RunTool}).Routes(ctx)
}

func (s Sysfs) Linked(namespace string) (bool, error) {
	aliases, err := filepath.Glob(filepath.Join(s.Root, protocol.InterfacePrefix+"*", "ifalias"))
	if err != nil {
		return false, err
	}
	for _, path := range aliases {
		alias, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENODEV) {
			continue // gone between the reads
		}
		if err != nil {
			return false, err
		}
		if owner, marked := protocol.ParseLinkAlias(strings.TrimSpace(string(alias))); marked && owner.UID == s.UID && owner.Namespace == namespace {
			return true, nil
		}
	}
	return false, nil
}
