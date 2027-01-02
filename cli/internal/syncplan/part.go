// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Part is what a strategy returns: steps, or parts with the order among them, never both. One without a step keeps its place in the order.
type Part struct {
	// Name is the part's name among those beside it. That of the whole plan is only for errors.
	Name string
	// Steps need only each other. In the plan the ID of a step has the path of its part before it, or is that path where it has none.
	Steps []Step
	Parts []Part
	// After has, by the path of a part below this one, all those that it waits for: "dns", "dns/zones".
	After map[string][]Edge
}

// Edge names a part that another one waits for, by its path, and how that part has to have ended.
type Edge struct {
	Part string
	Once Condition
}

// Condition is how what comes first has to have ended. A lower one is stricter.
type Condition int

const (
	// IsDone holds what waits where the first is not done.
	IsDone Condition = iota
	// HasEnded gives only the order: the first may be done, failed or held.
	HasEnded
)

// wait is a node that another one waits for.
type wait struct {
	node *node
	once Condition
}

// node is a step, or the point where a part begins or ends, and the nodes that it waits for.
type node struct {
	// name is the step's ID in the plan, or the path of the part.
	name  string
	step  *Step
	after []wait
	// Once it is settled, nearest are the steps that it waits for, without those that these wait for as strictly, which are in behind.
	nearest []wait
	behind  map[*node]Condition
	settled bool
}

// place is where a part is in the graph.
type place struct {
	begin, end *node
	parts      map[string]place
}

// find is the part at the path below this one.
func (p place) find(path string) (place, bool) {
	found := true
	for name := range strings.SplitSeq(path, "/") {
		if p, found = p.parts[name]; !found {
			return place{}, false
		}
	}
	return p, true
}

// graph is every node of a plan, in the order of its parts.
type graph []*node

// add adds the part at the path, and all below it. whole is the name of the plan.
func (g *graph) add(p Part, whole, path string) (place, error) {
	at := strings.TrimSuffix(whole+"/"+path, "/")
	here := place{&node{name: path}, &node{name: path}, map[string]place{}}
	here.end.after = []wait{{here.begin, IsDone}}
	*g = append(*g, here.begin)
	if len(p.Steps) > 0 && len(p.Parts) > 0 {
		return here, fmt.Errorf("%s: it has both steps and parts", at)
	}
	if err := g.addSteps(p.Steps, here, at); err != nil {
		return here, err
	}
	for _, part := range p.Parts {
		if part.Name == "" || strings.Contains(part.Name, "/") {
			return here, fmt.Errorf("%s: %q can't be the name of a part", at, part.Name)
		}
		if _, used := here.parts[part.Name]; used {
			return here, fmt.Errorf("%s: it has two parts %q", at, part.Name)
		}
		child, err := g.add(part, whole, below(path, part.Name))
		if err != nil {
			return here, err
		}
		child.begin.after = append(child.begin.after, wait{here.begin, IsDone})
		here.end.after = append(here.end.after, wait{child.end, IsDone})
		here.parts[part.Name] = child
	}
	*g = append(*g, here.end)
	for _, later := range slices.Sorted(maps.Keys(p.After)) {
		for _, edge := range p.After[later] {
			earlier := edge.Part
			waits, known := here.find(later)
			if !known {
				return here, fmt.Errorf("%s: %q is to wait for %q, and is no part of it", at, later, earlier)
			}
			first, known := here.find(earlier)
			if !known {
				return here, fmt.Errorf("%s: %q waits for %q, which is no part of it", at, later, earlier)
			}
			waits.begin.after = append(waits.begin.after, wait{first.end, edge.Once})
		}
	}
	return here, nil
}

// addSteps adds the steps of the part that is at here.
func (g *graph) addSteps(steps []Step, here place, at string) error {
	own := map[string]*node{}
	for _, s := range steps {
		n := &node{name: below(here.begin.name, s.ID), step: &s, after: []wait{{here.begin, IsDone}}}
		if own[s.ID] != nil {
			return fmt.Errorf("the plan has two steps %s", n.name)
		}
		own[s.ID] = n
		if !s.tells() {
			here.end.after = append(here.end.after, wait{n, IsDone})
		}
		*g = append(*g, n)
	}
	for _, s := range steps {
		for _, id := range s.Needs {
			if own[id] == nil {
				return fmt.Errorf("%s: step %q waits for %q, which is no step of it", at, s.ID, id)
			}
			if s.tells() || own[id].step.tells() {
				return fmt.Errorf("%s: step %q waits for %q, and one of them has nothing to run", at, s.ID, id)
			}
			own[s.ID].after = append(own[s.ID].after, wait{own[id], IsDone})
		}
	}
	return nil
}

// below is the path of name in the part at path.
func below(path, name string) string { return strings.Trim(path+"/"+name, "/") }

// settle finds the steps that n waits for, and refuses a circle. way are the nodes that wait for n.
func (n *node) settle(way []*node) error {
	if n.settled {
		return nil
	}
	if i := slices.Index(way, n); i >= 0 {
		return circle(way[i:])
	}
	n.behind = map[*node]Condition{}
	near := map[*node]Condition{}
	var found []*node
	for _, before := range n.after {
		if err := before.node.settle(append(way, n)); err != nil {
			return err
		}
		if before.node.step != nil {
			found = append(found, before.node)
			keepStrictest(near, before)
		}
		for _, w := range before.node.nearest {
			// Along one way the loosest condition is what is left.
			w.once = max(w.once, before.once)
			if before.node.step != nil {
				keepStrictest(n.behind, w)
				continue
			}
			found = append(found, w.node)
			keepStrictest(near, w)
		}
		for step, once := range before.node.behind {
			keepStrictest(n.behind, wait{step, max(once, before.once)})
		}
	}
	for _, step := range found {
		once, left := near[step]
		if behind, isBehind := n.behind[step]; left && (!isBehind || behind > once) {
			n.nearest = append(n.nearest, wait{step, once})
		}
		delete(near, step)
	}
	n.settled = true
	return nil
}

// keepStrictest keeps the strictest condition of every way to a step.
func keepStrictest(all map[*node]Condition, w wait) {
	if once, known := all[w.node]; !known || w.once < once {
		all[w.node] = w.once
	}
}

// circle names the parts that wait for each other, or the steps where only those do.
func circle(way []*node) error {
	var parts, steps []string
	for _, n := range way {
		names := &parts
		if n.step != nil {
			names = &steps
		}
		if !slices.Contains(*names, n.name) {
			*names = append(*names, n.name)
		}
	}
	if len(parts) > 0 {
		steps = parts
	}
	return fmt.Errorf("no step of %s can start: each waits for another", strings.Join(steps, ", "))
}

// steps are those of the whole, each with its ID in the plan and the steps it needs there.
func (whole Part) steps() ([]Step, error) {
	var g graph
	if _, err := g.add(whole, whole.Name, ""); err != nil {
		return nil, err
	}
	var steps []Step
	for _, n := range g {
		if err := n.settle(nil); err != nil {
			return nil, err
		}
		if n.step == nil {
			continue
		}
		s := *n.step
		s.ID, s.Needs = n.name, nil
		for _, before := range n.nearest {
			if before.once == IsDone {
				s.Needs = append(s.Needs, before.node.name)
			} else {
				s.follows = append(s.follows, before.node.name)
			}
		}
		steps = append(steps, s)
	}
	return steps, nil
}
