// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// roomy is what a destination's file says of the room it has.
const roomy = "reserve_mib: 1\ncpus: { exclusive: [], shared: [0] }\nhardware: { memory_mib: 2 }\n"

// The order in which the names a removal knows are refused.
func TestLookRefusesTheFirstWrongNameInOrder(t *testing.T) {
	move := func(cluster, to string) Choice { return Choice{VM{cluster, "cp-1"}, to} }
	drop := func(cluster string) Choice { return Choice{VM: VM{cluster, "cp-1"}} }
	for name, c := range map[string]struct {
		host     string
		clusters []string
		choices  []Choice
		another  []string // the files that say another name
		want     string   // the name the refusal is for, with its kind; empty for none
	}{
		"the host, a bad name":                    {"Atlas", []string{"ci"}, nil, nil, "host Atlas"},
		"the host, another name":                  {"atlas", []string{"ci"}, nil, []string{"atlas"}, "host atlas"},
		"a cluster in the folder, a bad name":     {"atlas", []string{"ci", "Obs"}, nil, nil, "cluster Obs"},
		"a cluster in the folder, another name":   {"atlas", []string{"ci", "obs"}, nil, []string{"obs"}, "cluster obs"},
		"the cluster of --move, a bad name":       {"atlas", []string{"ci"}, []Choice{move("Cd", "borealis")}, nil, "cluster Cd"},
		"the cluster of --destroy, a bad name":    {"atlas", []string{"ci"}, []Choice{drop("Cd")}, nil, "cluster Cd"},
		"a destination, a bad name":               {"atlas", []string{"ci"}, []Choice{move("ci", "Castor")}, nil, "host Castor"},
		"a destination, another name":             {"atlas", []string{"ci"}, []Choice{move("ci", "castor")}, []string{"castor"}, "host castor"},
		"the host and a cluster, bad names":       {"Atlas", []string{"Ci"}, nil, nil, "host Atlas"},
		"a cluster and a destination, bad names":  {"atlas", []string{"Ci"}, []Choice{move("ci", "Castor")}, nil, "cluster Ci"},
		"another name and a bad destination":      {"atlas", []string{"ci"}, []Choice{move("ci", "Castor")}, []string{"atlas"}, "host Castor"},
		"the host and a cluster say another name": {"atlas", []string{"ci"}, nil, []string{"atlas", "ci"}, "host atlas"},
		"a cluster and a destination say another": {"atlas", []string{"ci"}, []Choice{move("ci", "castor")}, []string{"ci", "castor"}, "cluster ci"},
		"a host file that is no part of the run":  {"atlas", []string{"ci"}, []Choice{move("ci", "borealis")}, []string{"castor"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write := func(path, name, text string) {
				for _, a := range c.another {
					if a == name {
						text = strings.Replace(text, "name: "+name, "name: other", 1)
					}
				}
				if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
					t.Fatal(err)
				}
			}
			for _, host := range []string{"atlas", "Atlas", "borealis", "castor", "Castor"} {
				write(topology.HostFile(root, host), host, "name: "+host+"\naddress: 192.0.2.1\n"+roomy)
			}
			for _, cluster := range c.clusters {
				write(topology.ClusterFile(root, cluster), cluster, "name: "+cluster+"\nhosts: wrong\n")
			}
			_, err := Look(context.Background(), tool.Plain(root), model.Open(root), c.host, c.choices...)
			if c.want == "" {
				if refused := new(topology.NameError); errors.As(err, &refused) {
					t.Errorf("refused: %v", err)
				}
				return
			}
			kind, wrong, _ := strings.Cut(c.want, " ")
			bad := topology.CheckName(topology.Kind(kind), wrong)
			want := "topology/" + kind + "s/" + wrong + ".yaml: name is other, but the file is " + wrong + ".yaml: correct the one that is wrong"
			if bad != nil {
				want = bad.Error()
			}
			if err == nil || err.Error() != want {
				t.Errorf("got %v, want %s", err, want)
			}
		})
	}
}
