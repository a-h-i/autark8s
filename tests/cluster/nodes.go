// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrRetryWatch = errors.New("retry node watch")

const MaxNotReady = 20 * time.Minute

type node struct {
	Metadata struct{ Name, UID, ResourceVersion string }
	Spec     struct{ Unschedulable bool }
	Status   struct {
		NodeInfo   struct{ BootID, OSImage string }
		Conditions []struct {
			Type, Status       string
			LastTransitionTime time.Time
		}
	}
}

func (n node) ready() (string, time.Time, error) {
	for _, c := range n.Status.Conditions {
		if c.Type == "Ready" && !c.LastTransitionTime.IsZero() && (c.Status == "True" || c.Status == "False" || c.Status == "Unknown") {
			return c.Status, c.LastTransitionTime, nil
		}
	}
	return "", time.Time{}, errors.New("missing or invalid Ready condition")
}

type nodeState struct {
	uid, boot, image   string
	cordoned, seenDown bool
	changes            int
}

type Outage struct {
	Node       string
	Start, End time.Time
}

type NodeWatch struct {
	Outages []Outage
	version string
	nodes   map[string]*nodeState
	down    string
	since   time.Time
}

func StartNodes(raw string, names []string, from string) (*NodeWatch, error) {
	expected := map[string]string{}
	for _, name := range names {
		expected[name] = from
	}
	if len(names) != len(expected) {
		return nil, errors.New("duplicate expected name")
	}
	return ReadyNodes(raw, expected)
}

func ReadyNodes(raw string, expected map[string]string) (*NodeWatch, error) {
	var list struct {
		Metadata struct{ ResourceVersion, Continue string }
		Items    []node
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil || list.Metadata.ResourceVersion == "" || list.Metadata.Continue != "" || len(expected) == 0 {
		return nil, errors.New("invalid or incomplete node list")
	}
	w := &NodeWatch{version: list.Metadata.ResourceVersion, nodes: make(map[string]*nodeState)}
	for _, n := range list.Items {
		name := n.Metadata.Name
		from := expected[name]
		if from == "" || w.nodes[name] != nil {
			return nil, errors.New("unexpected or duplicate node at start")
		}
		ready, _, err := n.ready()
		info := n.Status.NodeInfo
		if err != nil || ready != "True" || n.Spec.Unschedulable || n.Metadata.UID == "" || info.BootID == "" || info.OSImage != "Talos ("+from+")" {
			return nil, fmt.Errorf("%s: need a Ready, schedulable node on %s with identity and boot ID at start", name, from)
		}
		w.nodes[name] = &nodeState{uid: n.Metadata.UID, boot: info.BootID, image: info.OSImage}
	}
	if len(w.nodes) != len(expected) {
		return nil, errors.New("missing node at start")
	}
	return w, nil
}

// Resume the same watch at this opaque version, including during quiet periods.
func (w *NodeWatch) Version() string { return w.version }

func (w *NodeWatch) Observe(raw []byte) error {
	var event struct {
		Type   string
		Object struct {
			node
			Code int
		}
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		return errors.New("invalid watch event")
	}
	switch event.Type {
	case "BOOKMARK":
	case "MODIFIED":
		if err := w.update(event.Object.node); err != nil {
			return err
		}
	case "ERROR":
		if event.Object.Code == 410 {
			return errors.New("node watch expired, outage history incomplete")
		}
		return fmt.Errorf("%w: API error %d", ErrRetryWatch, event.Object.Code)
	default:
		return errors.New("unexpected watch event or changed node set")
	}
	if event.Object.Metadata.ResourceVersion == "" {
		return errors.New("missing watch resource version")
	}
	w.version = event.Object.Metadata.ResourceVersion
	return nil
}

func (w *NodeWatch) update(n node) error {
	name := n.Metadata.Name
	state := w.nodes[name]
	info := n.Status.NodeInfo
	if state == nil || state.uid != n.Metadata.UID || info.BootID == "" {
		return errors.New("changed node identity or missing boot ID")
	}
	ready, at, err := n.ready()
	if err != nil {
		return err
	}
	if state.boot != info.BootID {
		state.changes++
		if state.changes > 1 {
			return fmt.Errorf("%s: observed %d boot ID changes", name, state.changes)
		}
		state.boot = info.BootID
	}
	state.image = info.OSImage
	state.cordoned = n.Spec.Unschedulable
	if ready != "True" {
		if w.down == "" {
			if ready == "Unknown" {
				return fmt.Errorf("%s went directly from Ready to Unknown, outage start uncertain", name)
			}
			w.down, w.since = name, at
			state.seenDown = true
		} else if w.down != name {
			return fmt.Errorf("%s and %s both not Ready", w.down, name)
		}
	} else if w.down == name {
		if at.Before(w.since) || at.Sub(w.since) > MaxNotReady {
			return fmt.Errorf("%s: invalid outage %s, limit %s", name, at.Sub(w.since), MaxNotReady)
		}
		w.Outages = append(w.Outages, Outage{name, w.since, at})
		w.down = ""
	}
	return nil
}

// end is the resource version of the marker written to a node after the command finishes.
func (w *NodeWatch) Finish(end, target string) error {
	if end != w.version {
		return errors.New("node watch did not reach end marker")
	}
	if w.down != "" {
		return fmt.Errorf("%s still not Ready", w.down)
	}
	for name, state := range w.nodes {
		if !state.seenDown {
			return fmt.Errorf("%s never observed not Ready", name)
		}
		if state.changes != 1 {
			return fmt.Errorf("%s: observed %d boot ID changes, want one", name, state.changes)
		}
		if state.cordoned {
			return fmt.Errorf("%s still cordoned", name)
		}
		if state.image != "Talos ("+target+")" {
			return fmt.Errorf("%s: expected Talos %s", name, target)
		}
	}
	return nil
}
