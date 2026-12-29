// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package completion

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestOnlyNamesNoShellReadsAsCodeAreOffered(t *testing.T) {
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
	kept := []string{"ci", "node-2", "A", "Ada", "a/b/c", "bob@example.org", "net/edge_1", "_x", "9a", "a.b", "a-"}
	refused := []string{"a$(id)b", "a`id`b", "a;id", "a b", "a\nb", "ab\n", "a\tb", "a\x1b[2Jb", "aéb", "_activeHelp_ a",
		"-a", "a/-b", ".x", ".", "..", "a/..", "../a", "a/./b", "a/", "/b", "a//b", "@a", ""}
	for c := ' '; c <= '~'; c++ {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.@/", c) {
			refused = append(refused, "a"+string(c)+"b")
		}
	}
	names := func(string) ([]string, error) { return slices.Concat(kept, refused), nil }
	for name, complete := range map[string]cobra.CompletionFunc{"Names": Names(names), "Repeated": Repeated(names)} {
		if offers, _ := complete(cmd, nil, ""); !slices.Equal(offers, kept) {
			t.Errorf("%s: %q", name, offers)
		}
	}
}

func TestARepeatedFlagOffersNoNameTwice(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	listed := func(string) ([]string, error) { return []string{"atlas", "borealis"}, nil }
	for _, c := range []struct{ typed, offers []string }{
		{[]string{"--host", "atlas", "--host", ""}, []string{"borealis"}},
		{[]string{"--host=borealis", "--host="}, []string{"atlas"}},
		{[]string{"--host", "atlas", "--h"}, []string{"--help", "--host"}},
	} {
		cmd := &cobra.Command{Use: "add", Run: func(*cobra.Command, []string) {}}
		flags.AddProject(cmd)
		cmd.Flags().StringSlice("host", nil, "")
		if err := cmd.RegisterFlagCompletionFunc("host", Unused("host", Value(listed))); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(append([]string{cobra.ShellCompRequestCmd, "--project", root}, c.typed...))
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		var offers []string
		for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
			if name, _, _ := strings.Cut(line, "\t"); !strings.HasPrefix(name, ":") {
				offers = append(offers, name)
			}
		}
		slices.Sort(offers)
		if !slices.Equal(offers, c.offers) {
			t.Errorf("%q: %q", c.typed, offers)
		}
	}
}

func TestThePoolsAndVMsOfTheTypedCluster(t *testing.T) {
	root := t.TempDir()
	for path, text := range map[string]string{
		"autark8s.yaml":                     "",
		"topology/clusters/ci.yaml":         "name: ci\nnode_pools: { runners: { nodes: { ci-runner: {}, '$(id)': {} } }, controlplane: { nodes: { ci-control: {} } }, 'a b': {} }\n",
		"topology/clusters/production.yaml": "name: production\nnode_pools: { workers: { nodes: { production-worker: {} } } }\n",
	} {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	flags.AddProject(cmd)
	if err := cmd.ParseFlags([]string{"--project", root}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args         []string
		pools, nodes []string
	}{
		{[]string{"ci"}, []string{"controlplane", "runners"}, []string{"ci-control", "ci-runner"}},
		{nil, nil, nil},
		{[]string{"gone"}, nil, nil},
	} {
		for _, f := range []struct {
			complete cobra.CompletionFunc
			offers   []string
		}{{Pool, c.pools}, {Node, c.nodes}} {
			offers, directive := f.complete(cmd, c.args, "")
			if !slices.Equal(offers, f.offers) || directive != cobra.ShellCompDirectiveNoFileComp {
				t.Errorf("after %q: %q, %d, want %q", c.args, offers, directive, f.offers)
			}
		}
	}
}

func TestTheCLIsOwnWordsAreOfferedOutsideAProject(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	flags.AddProject(cmd)
	if err := cmd.ParseFlags([]string{"--project", t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	offers, directive := Words("os:reader", "os:etcd:backup")(cmd, nil, "")
	if !slices.Equal(offers, []string{"os:reader", "os:etcd:backup"}) || directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("%q, %d", offers, directive)
	}
}
