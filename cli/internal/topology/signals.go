// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// signals are what a cluster's Alloy can send, in the order the generated files list them.
var signals = []string{"metrics", "logs", "audit", "traces"}

// SignalNames are the signals there are.
func SignalNames() []string { return slices.Clone(signals) }

// StatesSignals says whether the cluster's topology file has telemetry.signals, an empty list included.
func (c Cluster) StatesSignals() bool {
	return yamledit.Key(yamledit.Deref(c.telemetry), "signals") != nil
}

// Signals are what the cluster sends to the project's ingest: telemetry.signals of its topology file, and none without it. It
// refuses a value it does not understand.
func (c Cluster) Signals() ([]string, error) {
	if c.telemetry == nil {
		return nil, nil
	}
	refuse := func(what string) ([]string, error) {
		return nil, fmt.Errorf("%s: %s; the signals are %s", c.path, what, strings.Join(signals, ", "))
	}
	node := yamledit.Deref(c.telemetry)
	others := len(node.Content) / 2
	if yamledit.Key(node, "retention") != nil {
		if others--; others == 0 {
			return nil, nil
		}
	}
	list := yamledit.Deref(yamledit.Get(node, "signals"))
	if list == nil || list.Kind != yaml.SequenceNode || others != 1 {
		return refuse("telemetry must be a mapping with a list of signals, retention or both, as {signals: [metrics, logs]}")
	}
	stated := map[string]bool{}
	for _, n := range list.Content {
		n = yamledit.Deref(n)
		if n.Kind != yaml.ScalarNode || !slices.Contains(signals, n.Value) {
			return refuse(fmt.Sprintf("telemetry.signals: %q is no signal", n.Value))
		}
		if stated[n.Value] {
			return refuse(fmt.Sprintf("telemetry.signals lists %s twice", n.Value))
		}
		stated[n.Value] = true
	}
	return slices.DeleteFunc(slices.Clone(signals), func(s string) bool { return !stated[s] }), nil
}
