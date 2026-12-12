// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Bridge is what the kernel holds at a network's number.
type Bridge int

const (
	// BridgeMissing: no interface has the network's name.
	BridgeMissing Bridge = iota
	// BridgeMine: the network daemon made the network for this user.
	BridgeMine
	// BridgeOther: the name is taken by another user's network, or by an interface the daemon did not make.
	BridgeOther
	// BridgeLeftover: a bridge the network daemon began and never marked, which it finishes or removes on request.
	BridgeLeftover
)

// Kernel reads the workstation's networks, without root.
type Kernel interface {
	Bridge(network int) (Bridge, error)
	// Link says whether an interface of a name exists.
	Link(name string) (bool, error)
}

// Sysfs reads the networks from /sys/class/net, by the name and alias the network daemon gives a network's bridge.
type Sysfs struct {
	Root string
	UID  uint32
}

// NewSysfs reads the networks of the user running the engine.
func NewSysfs() Sysfs {
	return Sysfs{Root: "/sys/class/net", UID: uint32(os.Getuid())}
}

// Bridge reads a network's bridge and the owner its alias names.
func (s Sysfs) Bridge(network int) (Bridge, error) {
	link := filepath.Join(s.Root, protocol.BridgeName(network))
	raw, err := os.ReadFile(filepath.Join(link, "ifalias"))
	alias := strings.TrimSpace(string(raw))
	owner, marked := protocol.NetworkOwner(alias)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return BridgeMissing, nil
	case err != nil:
		return BridgeMissing, err
	case marked && owner == s.UID:
		return BridgeMine, nil
	case alias == "" && isDir(filepath.Join(link, "bridge")) && isEmptyDir(filepath.Join(link, "brif")):
		return BridgeLeftover, nil
	default:
		return BridgeOther, nil
	}
}

// Link says whether /sys/class/net holds an interface of the name.
func (s Sysfs) Link(name string) (bool, error) {
	_, err := os.Lstat(filepath.Join(s.Root, name))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, err
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isEmptyDir(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) == 0
}
