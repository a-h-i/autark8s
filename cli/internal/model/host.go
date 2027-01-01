// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Host is a host's topology file, held to be changed and saved.
type Host struct {
	project *Project
	name    string
	path    string
	rel     string   // the path relative to the project
	was     []byte   // the text as it was read
	now     []byte   // and as it is to be
	used    []string // the top-level fields that were read or replaced
}

// Host reads the host's topology file, once, and refuses a wrong name and what is not one YAML document.
func (p *Project) Host(name string) (*Host, error) {
	if i := slices.IndexFunc(p.hosts, func(h *Host) bool { return h.name == name }); i >= 0 {
		return p.hosts[i], nil
	}
	raw, err := topology.ReadHostText(p.root, name)
	if err != nil {
		return nil, err
	}
	h := &Host{project: p, name: name, path: topology.HostFile(p.root, name), rel: filepath.ToSlash(topology.HostFile("", name)), was: raw, now: raw}
	if _, err := topology.HostParts(h.rel, raw); err != nil {
		return nil, err
	}
	p.hosts = append(p.hosts, h)
	return h, nil
}

// Name is the host's name.
func (h *Host) Name() string { return h.name }

// Path is the path of the host's topology file.
func (h *Host) Path() string { return h.path }

// Topology is the text of the topology file, with the changes that are not saved yet.
func (h *Host) Topology() []byte { return h.now }

// Read gives what the named top-level fields state, and refuses a fault in them.
func (h *Host) Read(fields ...string) (topology.Host, error) {
	h.use(fields...)
	return topology.HostParts(h.rel, h.now, fields...)
}

// ReadToReach is Read for a host about to be reached: it also refuses an address that another host has.
func (h *Host) ReadToReach(fields ...string) (topology.Host, error) {
	stated, err := h.Read(fields...)
	if err != nil {
		return topology.Host{}, err
	}
	names, err := h.project.Hosts()
	if err != nil {
		return topology.Host{}, err
	}
	var addresses []topology.Host
	for _, name := range names {
		rel := filepath.ToSlash(topology.HostFile("", name))
		// Host refuses a file with a wrong name, whose address is still compared.
		if _, err := h.project.Host(name); err != nil {
			h.project.unused(rel, err)
		}
		raw, err := os.ReadFile(topology.HostFile(h.project.root, name))
		if err != nil {
			h.project.unused(rel, err)
			continue
		}
		address, err := topology.ParseHostAddress(rel, raw)
		if err != nil {
			h.project.unused(rel, err)
			continue
		}
		if address.Address != "" {
			addresses = append(addresses, address)
		}
	}
	return stated, errors.Join(h.project.sharedAddresses(addresses, []string{h.name})...)
}

func (h *Host) use(fields ...string) {
	for _, field := range fields {
		if !slices.Contains(h.used, field) {
			h.used = append(h.used, field)
		}
	}
}

// HardwareChange is the text of a host's file, written in one layout, before and after its hardware was set.
type HardwareChange struct{ Was, Is []byte }

// Changed says the hardware is other than the file has.
func (c HardwareChange) Changed() bool { return !bytes.Equal(c.Was, c.Is) }

// SetHardware replaces the hardware block, which it does not judge, when the block states other hardware.
func (h *Host) SetHardware(hw project.Hardware) (HardwareChange, error) {
	h.use("hardware")
	file, err := yamledit.Parse(h.now)
	if err != nil {
		return HardwareChange{}, fmt.Errorf("%s: %w", h.rel, err)
	}
	block := file.Docs()[0].Get("hardware")
	if !block.Exists() {
		return HardwareChange{}, fmt.Errorf("%s: no hardware block", h.rel)
	}
	was, err := file.Bytes()
	if err != nil {
		return HardwareChange{}, fmt.Errorf("%s: %w", h.rel, err)
	}
	if same, err := states(block, hw); err != nil || same {
		return HardwareChange{Was: was, Is: was}, err
	}
	block.Set(hw)
	text, err := file.Bytes()
	if err != nil {
		return HardwareChange{}, fmt.Errorf("%s: %w", h.rel, err)
	}
	if _, err := topology.HostParts(h.rel, text, "hardware"); err != nil {
		return HardwareChange{}, err
	}
	h.now = text
	return HardwareChange{Was: was, Is: text}, nil
}

// states says whether the block holds the data of the value.
func states(block *yamledit.Node, value any) (bool, error) {
	text, err := yamledit.Marshal(value)
	if err != nil {
		return false, err
	}
	file, err := yamledit.Parse(text)
	if err != nil {
		return false, err
	}
	var is, want any
	if err := file.Docs()[0].Decode(&want); err != nil {
		return false, err
	}
	return block.Decode(&is) == nil && reflect.DeepEqual(is, want), nil
}

// Check is what Save and Delete refuse, without writing: a file that changed since it was read.
func (h *Host) Check() error {
	now, err := os.ReadFile(h.path)
	if err != nil || !bytes.Equal(now, h.was) {
		return errors.Join(fmt.Errorf("%s changed during operation", h.rel), err)
	}
	return nil
}

// Save writes the changed file; with nothing changed it writes nothing. An unknown field does not stop it: every change of a host is a repair.
func (h *Host) Save() error {
	if bytes.Equal(h.now, h.was) {
		return nil
	}
	if err := h.Check(); err != nil {
		return err
	}
	if err := replace(h.path, h.now); err != nil {
		return err
	}
	h.was = h.now
	return nil
}

// Delete removes the file, unless it changed since it was read; the error for one that is gone is fs.ErrNotExist.
func (h *Host) Delete() error {
	if err := h.Check(); err != nil {
		return err
	}
	return os.Remove(h.path)
}

// AddHost plans the starter file of a new host.
func (p *Project) AddHost(spec project.Host) (*Files, error) {
	if err := spec.CheckNewHost(p.root); err != nil {
		return nil, err
	}
	text, err := project.HostText(spec)
	if err != nil {
		return nil, err
	}
	files := NewFiles()
	files.Put(topology.HostFile(p.root, spec.Name), text)
	return files, nil
}
