// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestTabOnAFlagsValueOffersNoFileNames(t *testing.T) {
	const path, free = "a path", "free text"
	fileNames := map[string]string{
		"cluster dns add --credentials": path, "cluster dns writer add --credentials": path, "dns provider add --credentials": path, "--project": path, "admin add --ssh": path, "check --checks": path, "check --root": path, "cluster sync --trace": path, "host install --trace": path, "host configure --trace": path, "host update --trace": path, "host reboot --trace": path, "host wipe --trace": path,
		"cluster add --modules": path, "hetzner auction --config": path, "init --checkout": path,
		"admin add --age": free, "cluster add --api-hostname": free, "cluster add --artifact": free, "cluster add --digest": free,
		"cluster add --kubernetes-version": free, "cluster add --state-s3-bucket": free, "cluster add --state-s3-endpoint": free,
		"cluster add --state-s3-region": free, "dns infra set --zone": free, "cluster add --tag": free, "cluster add --talos-version": free,
		"hetzner auction watch --open-order": free, "host add --address": free, "host add --region": free,
		"observability set --url": free, "secret new --generate": free, "secret new --k8s-secret": free, "secret new --type": free, "update --to": "only the network knows the releases",
		"host prove mirror --degraded": "decided: typed once after a drive fails",
		"host replace-drive --old":     "decided: a person names the drive, the command never offers one",
		"host replace-drive --new":     "decided: a person names the drive, the command never offers one",
		"cluster add --storage-pool":   "decided: it has a default",
	}
	pressed := map[string]bool{}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		command := strings.Fields(c.CommandPath())[1:]
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			kind := f.Value.Type()
			if kind == "bool" || strings.HasPrefix(kind, "int") || strings.HasPrefix(kind, "uint") || strings.HasPrefix(kind, "float") {
				return
			}
			name := strings.Join(append(slices.Clone(command), "--"+f.Name), " ")
			pressed[name] = true
			line := append([]string{cobra.ShellCompRequestCmd}, command...)
			if len(strings.Fields(c.Use)) > 1 {
				line = append(line, "x")
			}
			var out bytes.Buffer
			tree := New("dev")
			tree.SetOut(&out)
			tree.SetErr(io.Discard)
			tree.SetArgs(append(line, "--"+f.Name, ""))
			if err := tree.Execute(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			directive, err := strconv.Atoi(strings.TrimPrefix(lines[len(lines)-1], ":"))
			if err != nil {
				t.Fatalf("%s: %q", name, out.String())
			}
			files := cobra.ShellCompDirective(directive)&cobra.ShellCompDirectiveNoFileComp == 0
			if _, excepted := fileNames[name]; files && !excepted {
				t.Errorf("%s: Tab falls back to file names", name)
			}
		})
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(New("dev"))
	for _, name := range slices.Sorted(maps.Keys(fileNames)) {
		if !pressed[name] {
			t.Errorf("%s is excepted, but no command has it", name)
		}
	}
}
