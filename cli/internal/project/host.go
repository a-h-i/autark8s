// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

//go:embed host.yaml.tmpl
var hostStarter string

var hostTemplate = template.Must(template.New("host").Funcs(template.FuncMap{"text": YAMLText, "quote": strconv.Quote}).Parse(hostStarter))

var driveIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:+-]*$`)

var macPattern = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)

// Host is what a host's starter file is written from. The starter gives every CPU to the VMs.
type Host struct {
	ProviderID int
	Name       string
	Region     string
	Address    string
	// CPUs are the server's CPU numbers, counting threads.
	CPUs     []int
	Hardware Hardware
}

// CPUsUpTo lists the CPUs 0 to n-1, as a server with n CPUs numbers them.
func CPUsUpTo(n int) []int {
	cpus := make([]int, n)
	for i := range cpus {
		cpus[i] = i
	}
	return cpus
}

// AnsibleGroups are groups of every inventory.
var AnsibleGroups = []string{"all", "hosts"}

// AnsibleWorkstation is a host name Ansible takes for the workstation.
const AnsibleWorkstation = "localhost"

// CheckNewHostName refuses a new host's name that breaks the name rule or that Ansible takes for something else.
func CheckNewHostName(name string) error {
	if err := topology.CheckName(topology.HostKind, name); err != nil {
		return err
	}
	if slices.Contains(AnsibleGroups, name) {
		return fmt.Errorf("no host is named %s: it is an Ansible group, and a play for it would run on every host", name)
	}
	if name == AnsibleWorkstation {
		return fmt.Errorf("no host is named %s: it is Ansible's name for the workstation, whose own tasks would run on this host", name)
	}
	return nil
}

// CheckNewHost verifies the destination before reading hardware or creating secrets.
func (h Host) CheckNewHost(root string) error {
	if err := CheckNewHostName(h.Name); err != nil {
		return err
	}
	if err := topology.CheckIPv4(h.Address); err != nil {
		return err
	}
	path := topology.HostFile(root, h.Name)
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: %w", path, ErrExists)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (h Host) validateStarter() error {
	if len(h.CPUs) < 1 {
		return errors.New("cpus must be 1 or more")
	}
	if err := checkRegion(h.Region); err != nil {
		return err
	}
	return h.Hardware.validate()
}

func (hw Hardware) validate() error {
	switch {
	case hw.MemoryMiB < 1:
		return errors.New("memory must be 1 MiB or more")
	case hw.Uplink.MAC != "" && !macPattern.MatchString(hw.Uplink.MAC):
		return fmt.Errorf("uplink MAC %q: six lower-case hex pairs split by colons", hw.Uplink.MAC)
	case hw.Uplink.Prefix < 0 || hw.Uplink.Prefix > 32:
		return fmt.Errorf("uplink prefix %d: 1 to 32", hw.Uplink.Prefix)
	}
	if hw.Uplink.Gateway != "" {
		if err := topology.CheckIPv4(hw.Uplink.Gateway); err != nil {
			return fmt.Errorf("uplink gateway: %w", err)
		}
	}
	for _, d := range hw.Drives {
		if !driveIDPattern.MatchString(d.ID) {
			return fmt.Errorf("drive id %q: letters, digits and . _ : + -, starting with a letter or digit", d.ID)
		}
	}
	return nil
}

// AddHost writes the host's starter file into the project, and never overwrites one. It gives the host its
// LUKS passphrase first, so a host file is never left without one.
func AddHost(ctx context.Context, env tool.Env, h Host) (string, Passphrase, error) {
	root := env.Root()
	path := topology.HostFile(root, h.Name)
	if err := h.CheckNewHost(root); err != nil {
		return path, Passphrase{}, err
	}
	if err := h.validateStarter(); err != nil {
		return "", Passphrase{}, err
	}
	var out bytes.Buffer
	if err := hostTemplate.Execute(&out, h); err != nil {
		return "", Passphrase{}, err
	}
	if err := checkSchema(topology.HostFile("", h.Name), out.Bytes()); err != nil {
		return "", Passphrase{}, err
	}
	passphrase, err := HostPassphrase(ctx, env, h.Name)
	if err != nil {
		return path, passphrase, err
	}
	return path, passphrase, writeNew(path, out.Bytes())
}

// WriteNew writes a file that must not exist yet.
func WriteNew(path string, content []byte) error { return writeNew(path, content) }

// writeNew writes a file that must not exist yet, creating its folder: to a temporary file beside it, then linked into place, so a file that appears meanwhile is never replaced.
func writeNew(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: %w", path, ErrExists)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), path); errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s: %w", path, ErrExists)
	} else if err != nil {
		return err
	}
	return nil
}
