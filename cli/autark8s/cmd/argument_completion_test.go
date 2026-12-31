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
)

func TestTabOnAnArgumentOffersNoFileNames(t *testing.T) {
	const name, path, free = "a new name", "a path", "free text"
	fileNames := map[string]string{
		"admin add <name>": name, "cluster add <name>": name, "cluster patch add [<name>]": name, "host add <name>": name,
		"vswitch add <name>": name, "secret new [<key>...]": name,
		"init [directory]": path, "secret new <path>": path,
		"cluster snapshot decrypt <file>": path, "cluster snapshot verify <file>": path, "cluster snapshot restore <file>": path,
		"cluster prove public-reply <hostname>": free, "repo set [url]": free,
	}
	pressed := map[string]bool{}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		command := strings.Fields(c.CommandPath())[1:]
		for i, argument := range strings.Fields(c.Use)[1:] {
			// What follows -- is another tool's.
			if strings.Contains(argument, "--") {
				break
			}
			argument = strings.TrimSuffix(argument, "...")
			id := strings.Join(append(slices.Clone(command), argument), " ")
			pressed[id] = true
			line := append([]string{cobra.ShellCompRequestCmd}, command...)
			line = append(line, slices.Repeat([]string{"x"}, i)...)
			var out bytes.Buffer
			tree := New("dev")
			tree.SetOut(&out)
			tree.SetErr(io.Discard)
			tree.SetArgs(append(line, ""))
			if err := tree.Execute(); err != nil {
				t.Fatalf("%s: %v", id, err)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			directive, err := strconv.Atoi(strings.TrimPrefix(lines[len(lines)-1], ":"))
			if err != nil {
				t.Fatalf("%s: %q", id, out.String())
			}
			files := cobra.ShellCompDirective(directive)&cobra.ShellCompDirectiveNoFileComp == 0
			if _, excepted := fileNames[id]; files && !excepted {
				t.Errorf("%s: Tab falls back to file names", id)
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(New("dev"))
	for _, id := range slices.Sorted(maps.Keys(fileNames)) {
		if !pressed[id] {
			t.Errorf("%s is excepted, but no command has that argument", id)
		}
	}
}
