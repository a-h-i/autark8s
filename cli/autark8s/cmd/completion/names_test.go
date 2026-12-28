// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package completion

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
)

// inProject is a command whose --project is a new project that holds the files.
func inProject(t *testing.T, files map[string]string) *cobra.Command {
	t.Helper()
	root := t.TempDir()
	if _, ok := files["autark8s.yaml"]; !ok {
		files["autark8s.yaml"] = ""
	}
	for path, text := range files {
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
	return cmd
}

func wantOffers(t *testing.T, what string, cmd *cobra.Command, complete cobra.CompletionFunc, args []string, want []string) {
	t.Helper()
	offers, directive := complete(cmd, args, "")
	if !slices.Equal(offers, want) || directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("%s after %q: %q, %d, want %q", what, args, offers, directive, want)
	}
}

func TestTheAdminsOfTheProject(t *testing.T) {
	cmd := inProject(t, map[string]string{"autark8s.yaml": "admins: {bob@example.org: {}, Ada: {}}\n"})
	wantOffers(t, "admins", cmd, Names(Admin), nil, []string{"Ada", "bob@example.org"})
	broken := inProject(t, map[string]string{"autark8s.yaml": "admins: [\n"})
	wantOffers(t, "a broken project file", broken, Names(Admin), nil, nil)
}

func TestTheVSwitchesThatEachCommandTakes(t *testing.T) {
	files := map[string]string{
		"topology/vswitches/blue.yaml":    "name: blue\nprovider_id: 1\nclusters: {}\n",
		"topology/vswitches/ingress.yaml": "name: ingress\nprovider_id: 2\nclusters: {ci: {addresses: []}}\n",
		"topology/vswitches/spare.yaml":   "name: spare\nclusters: {}\n",
		"topology/vswitches/tagged.yaml":  "name: tagged\nvlan: 4001\nclusters: {}\n",
	}
	cmd := inProject(t, files)
	wantOffers(t, "status", cmd, Names(Switch), nil, []string{"blue", "ingress", "spare", "tagged"})
	wantOffers(t, "sync", cmd, Names(SyncableSwitch), nil, []string{"blue", "ingress", "tagged"})
	wantOffers(t, "delete", cmd, Names(DeletableSwitch), nil, []string{"blue"})
	files["topology/vswitches/broken.yaml"] = "name: [\n"
	cmd = inProject(t, files)
	wantOffers(t, "status with a broken file", cmd, Names(Switch), nil, []string{"blue", "ingress", "spare", "tagged"})
	wantOffers(t, "delete with a broken file", cmd, Names(DeletableSwitch), nil, nil)
}

func TestTheSignalsThatAClusterCanGainOrLose(t *testing.T) {
	cmd := inProject(t, map[string]string{
		"topology/clusters/ci.yaml":     "telemetry: {signals: [logs, metrics]}\n",
		"topology/clusters/logs.yaml":   "",
		"topology/clusters/broken.yaml": "telemetry: {signals: [nothing]}\n",
	})
	all := []string{"metrics", "logs", "audit", "traces"}
	for _, c := range []struct {
		args         []string
		add, removed []string
	}{
		{[]string{"ci"}, []string{"audit", "traces"}, []string{"metrics", "logs"}},
		{[]string{"ci", "audit", "logs"}, []string{"traces"}, []string{"metrics"}},
		{[]string{"logs"}, all, nil},
		{[]string{"broken"}, nil, nil},
		{[]string{"gone"}, nil, nil},
	} {
		wantOffers(t, "add", cmd, AddSignals, c.args, c.add)
		wantOffers(t, "remove", cmd, RemoveSignals, c.args, c.removed)
	}
	wantOffers(t, "the cluster", cmd, AddSignals, nil, []string{"broken", "ci", "logs"})
}
