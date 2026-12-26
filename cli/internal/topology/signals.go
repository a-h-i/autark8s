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

var (
	// signals are what a cluster's Alloy can send, in the order the generated files list them.
	signals        = []string{"metrics", "logs", "audit", "traces"}
	defaultSignals = []string{"metrics", "logs", "audit"}
)

// Signals are what the cluster sends to the project's ingest: telemetry.signals of its topology file, else metrics, logs and
// audit. It refuses a value it does not understand.
func (c Cluster) Signals() ([]string, error) {
	if c.telemetry == nil {
		return slices.Clone(defaultSignals), nil
	}
	refuse := func(what string) ([]string, error) {
		return nil, fmt.Errorf("%s: %s; the signals are %s", c.path, what, strings.Join(signals, ", "))
	}
	node := yamledit.Deref(c.telemetry)
	list := yamledit.Deref(yamledit.Get(node, "signals"))
	if list == nil || list.Kind != yaml.SequenceNode || len(node.Content) != 2 {
		return refuse("telemetry must be a mapping with a list of signals, as {signals: [metrics, logs]}")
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
