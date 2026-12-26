// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package ansible runs the host collection's playbooks with the project's inventory.
package ansible

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Play is one run of a playbook of the host collection.
type Play struct {
	// Playbook is the playbook's name in the collection, such as host.
	Playbook string
	// Hosts are the hosts the run is limited to, each named by its file in topology/hosts/.
	Hosts []string
	// Check makes the run a dry run.
	Check bool
	// Yes answers a playbook's warnings ahead of time.
	Yes bool
	// Args go to ansible-playbook as they are.
	Args []string
	// LimitLast puts the limit after Args, so that no argument can replace it.
	LimitLast bool
	// BeforeRun writes host variables after inventory preflight.
	BeforeRun func() error
}

// Run prepares inventory and runs the playbook from the caller's folder.
func Run(ctx context.Context, env tool.Env, p Play, stdout, stderr io.Writer) (err error) {
	root := env.Root()
	source := env.Get("ANSIBLE_INVENTORY")
	plugin := "script"
	if source == "" {
		plugin = "yaml"
		if enabled := env.Get("ANSIBLE_INVENTORY_ENABLED"); enabled != "" && !yamlEnabled(enabled) {
			return errors.New("generated inventory requires the yaml plugin: add yaml to ANSIBLE_INVENTORY_ENABLED or unset it")
		}
		var raw []byte
		raw, err = inventory(root, p.Hosts)
		if err != nil {
			return fmt.Errorf("inventory: %w", err)
		}
		var folder string
		folder, err = os.MkdirTemp("", "autark8s-inventory.")
		if err != nil {
			return err
		}
		defer func() {
			if cleanup := os.RemoveAll(folder); cleanup != nil {
				err = errors.Join(err, cleanup)
			}
		}()
		source, err = filepath.Abs(folder)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(source, "hosts.yaml"), raw, 0600); err != nil {
			return err
		}
		if err := linkVars(root, source, p.BeforeRun != nil); err != nil {
			return err
		}
	}
	defaults := [][2]string{
		{"ANSIBLE_INVENTORY", source},
		{"ANSIBLE_INVENTORY_ENABLED", plugin},
		{"ANSIBLE_INVENTORY_ANY_UNPARSED_IS_FAILED", "True"},
		{"ANSIBLE_COLLECTIONS_PATH", filepath.Join(root, "ansible") + ":" + filepath.Join(root, "ansible", "collections")},
		{"ANSIBLE_VARS_ENABLED", "host_group_vars,community.sops.sops"},
		{"ANSIBLE_REMOTE_USER", "root"},
		{"ANSIBLE_PIPELINING", "True"},
	}
	if config := filepath.Join(root, "ansible", "ansible.cfg"); fileExists(config) {
		defaults = append(defaults, [2]string{"ANSIBLE_CONFIG", config})
	}
	for _, d := range defaults {
		if env.Get(d[0]) == "" {
			env = env.With(d[0], d[1])
		}
	}
	env = env.With("AUTARK8S_PROJECT", root)

	limit := []string{"--limit", strings.Join(p.Hosts, ",")}
	args := []string{"autark8s.host." + p.Playbook}
	if !p.LimitLast {
		args = append(args, limit...)
	}
	if p.Yes {
		args = append(args, "-e", `{"autark8s_yes": true}`)
	}
	if p.Check {
		args = append(args, "--check")
	}
	args = append(args, p.Args...)
	if p.LimitLast {
		args = append(args, limit...)
	}
	cmd := env.Command(ctx, "ansible-playbook", args...)
	// Paths in Args are relative to the caller's folder.
	cmd.Dir, cmd.Stdout, cmd.Stderr = "", stdout, stderr
	if err := ctx.Err(); err != nil {
		return err
	}
	if cmd.Err != nil {
		return cmd.Err
	}
	if p.BeforeRun != nil {
		if err := p.BeforeRun(); err != nil {
			return err
		}
	}
	err = cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func yamlEnabled(plugins string) bool {
	for name := range strings.SplitSeq(plugins, ",") {
		switch strings.TrimSpace(name) {
		case "yaml", "ansible.builtin.yaml", "ansible.legacy.yaml":
			return true
		}
	}
	return false
}

func linkVars(root, folder string, creatingHostVars bool) error {
	for _, dir := range []string{"group_vars", "host_vars"} {
		path := filepath.Join(root, "ansible", "inventory", dir)
		_, err := os.Lstat(path)
		if os.IsNotExist(err) {
			// An install can create host_vars while writing the first passphrase.
			if dir != "host_vars" || !creatingHostVars {
				continue
			}
		} else {
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return fmt.Errorf("%s: expected a directory", path)
			}
		}
		if err := os.Symlink(path, filepath.Join(folder, dir)); err != nil {
			return err
		}
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
