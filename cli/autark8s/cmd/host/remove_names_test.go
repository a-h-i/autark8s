// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Scenario 10: a destination typed at the prompt is checked when it is typed.
func TestAWrongDestinationTypedAtThePromptIsAskedAgain(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "topology/hosts/castor.yaml"), "name: other\n", 0o644)
	write(t, filepath.Join(root, "topology/hosts/borealis.yaml"), "name: borealis\n", 0o644)
	seen := hostremoval.Seen{Root: root, Host: "atlas", Hosts: []string{"atlas", "borealis", "castor"}, Clusters: []hostremoval.Cluster{
		{Name: "ci", Topology: topology.Cluster{Nodes: []topology.Node{{Name: "cp-1", Host: "atlas"}}}},
	}}
	var said bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetIn(interact.AsTerminal(strings.NewReader("Castor\ncastor\nborealis\n")))
	cmd.SetOut(&said)
	cmd.SetErr(&said)
	choices, err := askForTheRest(interact.New(cmd), seen, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) != 1 || choices[0].To != "borealis" {
		t.Errorf("chose %+v", choices)
	}
	out := said.String()
	question := "where does ci/cp-1 go"
	first := strings.Index(out, "\"Castor\" is not a host's name: lower-case letters, digits and dashes, starting with a letter\n")
	second := strings.Index(out, "topology/hosts/castor.yaml: name is other, but the file is castor.yaml: correct the one that is wrong\n")
	if first < 0 || second < first || strings.Count(out, question) != 3 || strings.Index(out[first:], question) < 0 || strings.Index(out[second:], question) < 0 {
		t.Errorf("the prompt said:\n%s", out)
	}
}
