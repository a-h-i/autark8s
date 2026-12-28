// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package completion

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/component"
)

func TestNames(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	listed := func(string) ([]string, error) { return []string{"ci"}, nil }
	unlisted := func(string) ([]string, error) { return []string{"ci"}, errors.New("unreadable") }
	for _, c := range []struct {
		name      string
		kind      Kind
		args      []string
		offers    []string
		directive cobra.ShellCompDirective
	}{
		{"the first argument", listed, nil, []string{"ci"}, cobra.ShellCompDirectiveNoFileComp},
		{"past the first argument", listed, []string{"ci"}, nil, cobra.ShellCompDirectiveDefault},
		{"names that can't be listed", unlisted, nil, nil, cobra.ShellCompDirectiveNoFileComp},
	} {
		cmd := &cobra.Command{}
		cmd.SetContext(context.Background())
		flags.AddProject(cmd)
		if err := cmd.ParseFlags([]string{"--project", root}); err != nil {
			t.Fatal(err)
		}
		offers, directive := Names(c.kind)(cmd, c.args, "")
		if !slices.Equal(offers, c.offers) || directive != c.directive {
			t.Errorf("%s: %q, %d", c.name, offers, directive)
		}
	}
}

func TestNamesOffersOneKindAPosition(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	flags.AddProject(cmd)
	if err := cmd.ParseFlags([]string{"--project", root}); err != nil {
		t.Fatal(err)
	}
	first := func(string) ([]string, error) { return []string{"ci"}, nil }
	var components []string
	for _, c := range component.List() {
		components = append(components, cobra.CompletionWithDesc(c.Name, c.Summary))
	}
	for _, c := range []struct {
		args      []string
		offers    []string
		directive cobra.ShellCompDirective
	}{
		{nil, []string{"ci"}, cobra.ShellCompDirectiveNoFileComp},
		{[]string{"ci"}, components, cobra.ShellCompDirectiveNoFileComp},
		{[]string{"ci", "app:zot"}, nil, cobra.ShellCompDirectiveDefault},
	} {
		offers, directive := Names(first, Component)(cmd, c.args, "")
		if !slices.Equal(offers, c.offers) || directive != c.directive {
			t.Errorf("after %q: %q, %d", c.args, offers, directive)
		}
	}
}

func TestRepeatedOffersNoNameTwice(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	flags.AddProject(cmd)
	if err := cmd.ParseFlags([]string{"--project", root}); err != nil {
		t.Fatal(err)
	}
	listed := func(string) ([]string, error) { return []string{"atlas", "borealis"}, nil }
	offers, directive := Repeated(listed)(cmd, []string{"atlas"}, "")
	if !slices.Equal(offers, []string{"borealis"}) || directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("%q, %d", offers, directive)
	}
}

func TestOnlyNamesTheSchemasAllowAreOffered(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	flags.AddProject(cmd)
	if err := cmd.ParseFlags([]string{"--project", root}); err != nil {
		t.Fatal(err)
	}
	refused := []string{"a$(id)b", "a`id`b", "a;id", "a b", "a\nb", "a\tb", "a\x1b[2Jb", "_activeHelp_ a", "-a", "A", "a/b/c", "a/", "/b", ""}
	names := func(string) ([]string, error) { return append([]string{"ci", "node-2"}, refused...), nil }
	for name, complete := range map[string]cobra.CompletionFunc{"Names": Names(names), "Repeated": Repeated(names)} {
		if offers, _ := complete(cmd, nil, ""); !slices.Equal(offers, []string{"ci", "node-2"}) {
			t.Errorf("%s: %q", name, offers)
		}
	}
	vms := func(string) ([]string, error) { return append([]string{"ci/worker-1"}, refused...), nil }
	if offers, _ := Names(vms)(cmd, nil, ""); !slices.Equal(offers, []string{"ci/worker-1"}) {
		t.Errorf("a VM: %q", offers)
	}
}
