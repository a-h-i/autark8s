// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"slices"
	"strings"
)

// signals are what a cluster's Alloy can send, in the order the generated files list them.
var signals = []string{"metrics", "logs", "audit", "traces"}

// SignalNames are the signals there are.
func SignalNames() []string { return slices.Clone(signals) }

// StatesSignals says whether the cluster's topology file has telemetry.signals, an empty list included.
func (c Cluster) StatesSignals() bool {
	return c.telemetry != nil && c.telemetry.Get("signals").Exists()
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
	var stated map[string]any
	if err := c.telemetry.Decode(&stated); err != nil {
		stated = nil
	}
	if _, both := stated["retention"]; both {
		delete(stated, "retention")
		if len(stated) == 0 {
			return nil, nil
		}
	}
	list, isList := stated["signals"].([]any)
	if !isList || len(stated) != 1 {
		return refuse("telemetry must be a mapping with a list of signals, retention or both, as {signals: [metrics, logs]}")
	}
	sent := map[string]bool{}
	for _, item := range list {
		name, _ := item.(string)
		if !slices.Contains(signals, name) {
			return refuse(fmt.Sprintf("telemetry.signals: %q is no signal", fmt.Sprint(item)))
		}
		if sent[name] {
			return refuse(fmt.Sprintf("telemetry.signals lists %s twice", name))
		}
		sent[name] = true
	}
	return slices.DeleteFunc(slices.Clone(signals), func(s string) bool { return !sent[s] }), nil
}

// CheckSignals refuses a name that is no signal.
func CheckSignals(names []string) error {
	for _, n := range names {
		if !slices.Contains(signals, n) {
			return fmt.Errorf("%q is no signal; the signals are %s", n, strings.Join(signals, ", "))
		}
	}
	return nil
}
