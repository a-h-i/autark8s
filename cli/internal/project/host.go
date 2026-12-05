// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"text/template"
)

//go:embed host.yaml.tmpl
var hostStarter string

var hostTemplate = template.Must(template.New("host").Parse(hostStarter))

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

var regionPattern = regexp.MustCompile(`^[a-z][a-z0-9-.]*$`)

// Host is what a host's starter file is written from.
type Host struct {
	Name      string
	Region    string
	Address   string
	CPUs      int
	MemoryMiB int
}

// Shared lists every CPU of the host: the starter gives them all to the VMs.
func (h Host) Shared() []int {
	cpus := make([]int, h.CPUs)
	for i := range cpus {
		cpus[i] = i
	}
	return cpus
}

func (h Host) validate() error {
	switch {
	case !namePattern.MatchString(h.Name):
		return fmt.Errorf("name %q: lower-case letters, digits and dashes, starting with a letter", h.Name)
	case !regionPattern.MatchString(h.Region):
		return fmt.Errorf("region %q: lower-case letters, digits, dashes and dots, starting with a letter", h.Region)
	case h.CPUs < 1:
		return errors.New("cpus must be 1 or more")
	case h.MemoryMiB < 1:
		return errors.New("memory must be 1 MiB or more")
	}
	if addr, err := netip.ParseAddr(h.Address); err != nil || !addr.Is4() {
		return fmt.Errorf("address %q is not an IPv4 address", h.Address)
	}
	return nil
}

// AddHost writes the host's starter file into the project at root, and never overwrites one.
func AddHost(root string, h Host) (string, error) {
	if err := h.validate(); err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := hostTemplate.Execute(&out, h); err != nil {
		return "", err
	}
	path := filepath.Join(root, "topology", "hosts", h.Name+".yaml")
	return path, writeNew(path, out.Bytes())
}

// writeNew writes a file that must not exist yet, creating its folder.
func writeNew(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s: %w", path, ErrExists)
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
