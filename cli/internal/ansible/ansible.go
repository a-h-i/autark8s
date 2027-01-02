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
	"regexp"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/terminal"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Play is one run of a playbook of the host collection.
type Play struct {
	// Playbook is the playbook's name in the collection, such as host.
	Playbook string
	// Hosts are the hosts the run is limited to, each named by its file in topology/hosts/.
	Hosts []string
	// Inventory is that of the Held for the hosts.
	Inventory []byte
	// Check makes the run a dry run.
	Check bool
	// Yes answers the warnings of the collection a project has pinned, which can be older than this command.
	Yes bool
	// Diff also shows what changes in each file.
	Diff bool
	// Log is the file Ansible adds its log to, with each step and how it reached the host; empty keeps none.
	Log string
	// Vars are extra variables, each as ansible-playbook's -e takes it. They outrank those of the inventory.
	Vars []string
	// BeforeRun writes host and group variables after inventory preflight.
	BeforeRun func() error
}

// KeepAlive has SSH ask a silent host for an answer every so many seconds and end the connection after count without one:
// a host that loses its power closes no connection. The options the environment gives SSH stay and come first. Those of an
// ansible.cfg stay alone, since the variable would replace them.
func KeepAlive(env tool.Env, seconds, count int) tool.Env {
	const extra = "ANSIBLE_SSH_EXTRA_ARGS"
	given := env.Get(extra)
	if given == "" && configSets(env, extraArgsSetting) {
		return env
	}
	return env.With(extra, strings.TrimSpace(fmt.Sprintf("%s -o ServerAliveInterval=%d -o ServerAliveCountMax=%d", given, seconds, count)))
}

// configSets looks for the setting in every ansible.cfg Ansible could take.
func configSets(env tool.Env, setting *regexp.Regexp) bool {
	for _, path := range []string{
		env.Get("ANSIBLE_CONFIG"), filepath.Join(env.Root(), "ansible", "ansible.cfg"),
		"ansible.cfg", filepath.Join(env.Get("HOME"), ".ansible.cfg"), "/etc/ansible/ansible.cfg",
	} {
		raw, err := os.ReadFile(path)
		if err == nil && setting.Match(raw) {
			return true
		}
	}
	return false
}

var (
	extraArgsSetting   = regexp.MustCompile(`(?mi)^\s*ssh_extra_args\s*[=:]`)
	interpreterSetting = regexp.MustCompile(`(?mi)^\s*interpreter_python\s*[=:]`)
)

// Run lays out the inventory and runs the playbook from the caller's folder.
func Run(ctx context.Context, env tool.Env, p Play, stdout, stderr io.Writer) (err error) {
	root := env.Root()
	source := env.Get("ANSIBLE_INVENTORY")
	plugin, generated := "script", source == ""
	if generated {
		plugin = "yaml"
		if enabled := env.Get("ANSIBLE_INVENTORY_ENABLED"); enabled != "" && !yamlEnabled(enabled) {
			return errors.New("generated inventory requires the yaml plugin: add yaml to ANSIBLE_INVENTORY_ENABLED or unset it")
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
		if err := os.WriteFile(filepath.Join(source, "hosts.yaml"), p.Inventory, 0600); err != nil {
			return err
		}
		if err := linkVars(root, source); err != nil {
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
	if !configSets(env, interpreterSetting) {
		// The system's Python, which has dnf's and SELinux's modules. Discovery prefers a newer one that someone installed.
		defaults = append(defaults, [2]string{"ANSIBLE_PYTHON_INTERPRETER", "/usr/bin/python3"})
	}
	for _, d := range defaults {
		if env.Get(d[0]) == "" {
			env = env.With(d[0], d[1])
		}
	}
	env = env.With("AUTARK8S_PROJECT", root)
	if p.Log != "" {
		env = env.With("ANSIBLE_LOG_PATH", p.Log).With("ANSIBLE_LOG_VERBOSITY", "3")
	}

	args := []string{"autark8s.host." + p.Playbook, "--limit", strings.Join(p.Hosts, ",")}
	if p.Yes {
		args = append(args, "-e", `{"autark8s_yes": true}`)
	}
	if p.Check {
		args = append(args, "--check")
	}
	if p.Diff {
		args = append(args, "--diff")
	}
	for _, vars := range p.Vars {
		args = append(args, "-e", vars)
	}
	cmd := env.Command(ctx, "ansible-playbook", args...)
	// Paths in Ansible's own variables are relative to the caller's folder.
	cmd.Dir, cmd.Stdout, cmd.Stderr = "", terminal.Raw(stdout), terminal.Raw(stderr)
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
		if generated {
			if err := linkVars(root, source); err != nil {
				return err
			}
		}
	}
	err = cmd.Run()
	if err != nil && ctx.Err() != nil {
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

// linkVars links the project's folders of variables into the inventory's folder, those that exist and are not linked yet.
func linkVars(root, folder string) error {
	for _, dir := range varFolders {
		path := filepath.Join(root, "ansible", "inventory", dir)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s: expected a directory", path)
		}
		if err := os.Symlink(path, filepath.Join(folder, dir)); err != nil && !os.IsExist(err) {
			return err
		}
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
