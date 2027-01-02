// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"context"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// one is a leaf with one step.
func one(n *noted, name string) Part {
	return Part{Name: name, Steps: []Step{{Title: name, Run: n.call(name)}}}
}

// zone is a leaf that orders its own steps.
func zone(n *noted, name string) Part {
	return Part{Name: name, Steps: []Step{
		{ID: "delegate", Title: "delegate " + name, Needs: []string{"make"}, Run: n.call("delegate " + name)},
		{ID: "make", Title: "make " + name, Run: n.call("make " + name)},
	}}
}

// names is made of parts of its own: two zones, and deletes after both.
func names(n *noted) Part {
	return Part{Name: "names", Parts: []Part{zone(n, "a.example"), zone(n, "b.example"), one(n, "deletes")},
		After: map[string][]Edge{"deletes": {{"a.example", IsDone}, {"b.example", IsDone}}}}
}

func listed(t *testing.T, whole Part) string {
	t.Helper()
	plan, err := New(whole)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(strings.Join(plan.List(), "\n")), " ")
}

func TestThePartThatComposesGivesTheOrder(t *testing.T) {
	n := &noted{}
	for name, c := range map[string]struct {
		whole Part
		want  string
	}{
		"nothing waits": {Part{Name: "all", Parts: []Part{one(n, "x"), one(n, "y")}}, "1. x 2. y"},
		"the same parts in another order": {Part{Name: "all", Parts: []Part{one(n, "x"), one(n, "y")}, After: map[string][]Edge{"x": {{"y", IsDone}}}},
			"1. y 2. x after 1"},
		"after all of a part made of parts": {Part{Name: "all", Parts: []Part{one(n, "x"), names(n)}, After: map[string][]Edge{"x": {{"names", IsDone}}}},
			"1. make a.example 2. delegate a.example after 1 3. make b.example 4. delegate b.example after 3 5. deletes after 2, 4 6. x after 5"},
		"a part made of parts after another": {Part{Name: "all", Parts: []Part{names(n), one(n, "x")}, After: map[string][]Edge{"names": {{"x", IsDone}}}},
			"1. x 2. make a.example after 1 3. delegate a.example after 2 4. make b.example after 1 5. delegate b.example after 4 6. deletes after 3, 5"},
		"between two parts of one": {Part{Name: "all", Parts: []Part{names(n), one(n, "x")}, After: map[string][]Edge{"x": {{"names/a.example", IsDone}}, "names/deletes": {{"x", IsDone}}}},
			"1. make a.example 2. delegate a.example after 1 3. make b.example 4. delegate b.example after 3 5. x after 2 6. deletes after 4, 5"},
		"three levels deep": {Part{Name: "all", Parts: []Part{one(n, "x"), {Name: "deep", Parts: []Part{names(n)}}}, After: map[string][]Edge{"x": {{"deep/names/b.example", IsDone}}}},
			"1. make a.example 2. delegate a.example after 1 3. make b.example 4. delegate b.example after 3 5. x after 4 6. deletes after 2, 4"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := listed(t, c.whole); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestAStepIsNamedByWhereItsPartIs(t *testing.T) {
	n := &noted{}
	plan, err := New(Part{Name: "all", Parts: []Part{one(n, "x"), names(n)}})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range plan.Execute(t.Context(), nil) {
		ids = append(ids, r.ID)
	}
	want := []string{"x", "names/a.example/make", "names/a.example/delegate", "names/b.example/make", "names/b.example/delegate", "names/deletes"}
	if !slices.Equal(ids, want) {
		t.Errorf("got %q, want %q", ids, want)
	}
}

func TestAPartWithoutStepsKeepsItsPlace(t *testing.T) {
	for name, empty := range map[string]Part{
		"no step":                {Name: "b"},
		"parts without steps":    {Name: "b", Parts: []Part{{Name: "one"}, {Name: "two"}}, After: map[string][]Edge{"two": {{"one", IsDone}}}},
		"parts that do not wait": {Name: "b", Parts: []Part{{Name: "one"}, {Name: "two"}}},
	} {
		t.Run(name, func(t *testing.T) {
			n := &noted{fails: "a"}
			// It is listed last, and c first, so that only the needs can give the order.
			whole := Part{Name: "all", Parts: []Part{one(n, "c"), one(n, "beside"), one(n, "a"), empty}, After: map[string][]Edge{"c": {{"b", IsDone}}, "b": {{"a", IsDone}}}}
			if got, want := listed(t, whole), "1. beside 2. a 3. c after 2"; got != want {
				t.Errorf("got %s, want %s", got, want)
			}
			plan, err := New(whole)
			if err != nil {
				t.Fatal(err)
			}
			got := plan.Execute(t.Context(), nil)
			if want := (Results{{"beside", Done, nil}, {"a", Failed, errBroken}, {"c", Held, nil}}); !slices.Equal(got, want) {
				t.Errorf("ended %v, want %v", got, want)
			}
		})
	}
}

func TestAnEmptyPartThatWaitsForNothingDelaysNothing(t *testing.T) {
	n := &noted{}
	whole := Part{Name: "all", Parts: []Part{one(n, "c"), one(n, "beside"), {Name: "b"}}, After: map[string][]Edge{"c": {{"b", IsDone}}}}
	if got, want := listed(t, whole), "1. c 2. beside"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestAnOrderThatCannotHoldIsRefused(t *testing.T) {
	n := &noted{}
	with := func(after map[string][]Edge) Part {
		return Part{Name: "sync", Parts: []Part{names(n), one(n, "vms"), {Name: "none"}}, After: after}
	}
	for name, c := range map[string]struct {
		whole Part
		want  string
	}{
		"a name that is no part":           {with(map[string][]Edge{"vms": {{"names/a.exmple", IsDone}}}), `sync: "vms" waits for "names/a.exmple", which is no part of it`},
		"a name that is no part, to wait":  {with(map[string][]Edge{"vsm": {{"names", IsDone}}}), `sync: "vsm" is to wait for "names", and is no part of it`},
		"a step, which is no part":         {with(map[string][]Edge{"vms": {{"names/a.example/make", IsDone}}}), `sync: "vms" waits for "names/a.example/make", which is no part of it`},
		"one named by a part without step": {with(map[string][]Edge{"none": {{"dns", IsDone}}}), `sync: "none" waits for "dns", which is no part of it`},
		"one named further in": {Part{Name: "sync", Parts: []Part{{Name: "dns", Parts: []Part{{Name: "a"}}, After: map[string][]Edge{"a": {{"vms", IsDone}}}}, {Name: "vms"}}},
			`sync/dns: "a" waits for "vms", which is no part of it`},
		"a need that is no step": {Part{Name: "sync", Parts: []Part{{Name: "dns", Steps: []Step{{ID: "a", Needs: []string{"vms"}}}}, {Name: "vms"}}},
			`sync/dns: step "a" waits for "vms", which is no step of it`},
		"a circle":                       {with(map[string][]Edge{"vms": {{"names", IsDone}}, "names": {{"vms", IsDone}}}), "no step of names, vms can start: each waits for another"},
		"a circle across levels":         {with(map[string][]Edge{"vms": {{"names", IsDone}}, "names/deletes": {{"vms", IsDone}}}), "no step of names/deletes, vms, names can start: each waits for another"},
		"a circle of a part and its own": {with(map[string][]Edge{"names": {{"names/deletes", IsDone}}}), "no step of names, names/deletes can start: each waits for another"},
		"a circle without a step": {Part{Name: "sync", Parts: []Part{{Name: "a"}, {Name: "b"}}, After: map[string][]Edge{"a": {{"b", IsDone}}, "b": {{"a", IsDone}}}},
			"no step of a, b can start: each waits for another"},
		"steps and parts in one": {Part{Name: "sync", Parts: []Part{{Name: "a", Steps: []Step{{}}, Parts: []Part{{Name: "b"}}}}}, "sync/a: it has both steps and parts"},
		"two parts of one name":  {Part{Name: "sync", Parts: []Part{{Name: "a"}, {Name: "a"}}}, `sync: it has two parts "a"`},
		"a part without a name":  {Part{Name: "sync", Parts: []Part{{}}}, `sync: "" can't be the name of a part`},
		"a name that is a path":  {Part{Name: "sync", Parts: []Part{{Name: "a/b"}}}, `sync: "a/b" can't be the name of a part`},
		"two steps of one ID":    {Part{Name: "sync", Parts: []Part{{Name: "a", Steps: []Step{{ID: "b"}, {ID: "b"}}}}}, "the plan has two steps a/b"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(c.whole); err == nil || err.Error() != c.want {
				t.Errorf("got %v\nwant %s", err, c.want)
			}
		})
	}
}

func TestAStepNeedsOnlyTheNearestStepsBeforeIt(t *testing.T) {
	n := &noted{}
	plan, err := New(Part{Name: "sync",
		Parts: []Part{one(n, "kubernetes"), {Name: "dns", Parts: []Part{one(n, "zone"), one(n, "api"), one(n, "deletes")}}, one(n, "vms")},
		After: map[string][]Edge{"dns/api": {{"kubernetes", IsDone}}, "vms": {{"kubernetes", IsDone}, {"dns/api", IsDone}}, "dns/deletes": {{"kubernetes", IsDone}, {"dns/api", IsDone}, {"vms", IsDone}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	needs := map[string][]string{}
	for _, s := range plan.steps {
		needs[s.ID] = s.Needs
	}
	want := map[string][]string{"kubernetes": nil, "dns/zone": nil, "dns/api": {"kubernetes"}, "vms": {"dns/api"}, "dns/deletes": {"vms"}}
	if !maps.EqualFunc(needs, want, slices.Equal) {
		t.Errorf("got %q, want %q", needs, want)
	}
}

func TestALongChainOfPartsIsListedAtOnce(t *testing.T) {
	const parts = 300
	whole := Part{Name: "all", After: map[string][]Edge{}}
	for i := range parts {
		name := strconv.Itoa(i)
		whole.Parts = append(whole.Parts, Part{Name: name, Steps: []Step{{Title: name}}})
		if i > 0 {
			whole.After[name] = []Edge{{strconv.Itoa(i - 1), IsDone}}
		}
	}
	listed := make(chan []string, 1)
	go func() {
		plan, err := New(whole)
		if err != nil {
			t.Error(err)
		}
		listed <- plan.List()
	}()
	select {
	case lines := <-listed:
		if last := lines[len(lines)-1]; len(lines) != parts || !strings.HasSuffix(last, " after 299") {
			t.Errorf("%d lines, the last %q", len(lines), last)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not listed after 10 seconds")
	}
}

func TestAPartIsDoneOnceEveryStepInItIs(t *testing.T) {
	for fails, want := range map[string]map[string]bool{
		"":               {"names": true, "names/a.example": true, "names/a.example/make": true, "names/b.example": true, "x": true, "name": false, "none": false},
		"make b.example": {"names": false, "names/a.example": true, "names/b.example": false, "names/deletes": false, "x": true},
	} {
		n := &noted{fails: fails}
		plan, err := New(Part{Name: "all", Parts: []Part{names(n), one(n, "x"), {Name: "none"}}})
		if err != nil {
			t.Fatal(err)
		}
		ended := plan.Execute(t.Context(), nil)
		for path, done := range want {
			if ended.Done(path) != done {
				t.Errorf("failing %q: %s done is %t", fails, path, !done)
			}
		}
	}
}

// How the first has to have ended decides what a later step does, through parts without a step and over every way there is.
func TestAnEdgeHoldsOnlyWhereItWaitsForWhatIsDone(t *testing.T) {
	n := &noted{}
	order := func(after map[string][]Edge, names ...string) Part {
		whole := Part{Name: "all", After: after}
		for _, name := range names {
			part := Part{Name: name}
			if name != "empty" {
				part = one(n, name)
			}
			whole.Parts = append(whole.Parts, part)
		}
		return whole
	}
	for name, c := range map[string]struct {
		whole Part
		fails string
		// list and ended are in the order of the run.
		list  string
		ended Results
	}{
		"done, after a failure": {order(map[string][]Edge{"b": {{"a", IsDone}}}, "b", "a"), "a",
			"1. a 2. b after 1", Results{{"a", Failed, errBroken}, {"b", Held, nil}}},
		"ended, after a failure": {order(map[string][]Edge{"b": {{"a", HasEnded}}}, "b", "a"), "a",
			"1. a 2. b", Results{{"a", Failed, errBroken}, {"b", Done, nil}}},
		"ended, after one that is done": {order(map[string][]Edge{"b": {{"a", HasEnded}}}, "b", "a"), "",
			"1. a 2. b", Results{{"a", Done, nil}, {"b", Done, nil}}},
		"ended, after one that is held": {order(map[string][]Edge{"c": {{"b", HasEnded}}, "b": {{"a", IsDone}}}, "c", "b", "a"), "a",
			"1. a 2. b after 1 3. c", Results{{"a", Failed, errBroken}, {"b", Held, nil}, {"c", Done, nil}}},
		"done twice through an empty part": {order(map[string][]Edge{"b": {{"empty", IsDone}}, "empty": {{"a", IsDone}}}, "b", "empty", "a"), "a",
			"1. a 2. b after 1", Results{{"a", Failed, errBroken}, {"b", Held, nil}}},
		"ended, then done through an empty part": {order(map[string][]Edge{"b": {{"empty", IsDone}}, "empty": {{"a", HasEnded}}}, "b", "empty", "a"), "a",
			"1. a 2. b", Results{{"a", Failed, errBroken}, {"b", Done, nil}}},
		"done, then ended through an empty part": {order(map[string][]Edge{"b": {{"empty", HasEnded}}, "empty": {{"a", IsDone}}}, "b", "empty", "a"), "a",
			"1. a 2. b", Results{{"a", Failed, errBroken}, {"b", Done, nil}}},
		"ended through an empty part, and done beside it": {order(map[string][]Edge{"b": {{"empty", IsDone}, {"a", IsDone}}, "empty": {{"a", HasEnded}}}, "b", "empty", "a"), "a",
			"1. a 2. b after 1", Results{{"a", Failed, errBroken}, {"b", Held, nil}}},
		"both conditions on one part": {order(map[string][]Edge{"b": {{"a", IsDone}, {"a", HasEnded}}}, "b", "a"), "a",
			"1. a 2. b after 1", Results{{"a", Failed, errBroken}, {"b", Held, nil}}},
		"ended through a step, and done beside it": {order(map[string][]Edge{"c": {{"b", IsDone}, {"a", IsDone}}, "b": {{"a", HasEnded}}}, "c", "b", "a"), "a",
			"1. a 2. b 3. c after 1, 2", Results{{"a", Failed, errBroken}, {"b", Done, nil}, {"c", Held, nil}}},
		"done through a step that only has to have ended, and done beside it": {order(map[string][]Edge{"c": {{"b", HasEnded}, {"a", IsDone}}, "b": {{"a", IsDone}}}, "c", "b", "a"), "a",
			"1. a 2. b after 1 3. c after 1", Results{{"a", Failed, errBroken}, {"b", Held, nil}, {"c", Held, nil}}},
		"done through a step, and ended beside it": {order(map[string][]Edge{"c": {{"b", IsDone}, {"a", HasEnded}}, "b": {{"a", IsDone}}}, "c", "b", "a"), "a",
			"1. a 2. b after 1 3. c after 2", Results{{"a", Failed, errBroken}, {"b", Held, nil}, {"c", Held, nil}}},
	} {
		t.Run(name, func(t *testing.T) {
			n.fails = c.fails
			if got := listed(t, c.whole); got != c.list {
				t.Errorf("listed %s, want %s", got, c.list)
			}
			plan, err := New(c.whole)
			if err != nil {
				t.Fatal(err)
			}
			if got := plan.Execute(t.Context(), nil); !slices.Equal(got, c.ended) {
				t.Errorf("ended %v, want %v", got, c.ended)
			}
		})
	}
}

// drawn is a part of random depth with random edges among the parts beside each other.
func drawn(r *rand.Rand, depth int) Part {
	p := Part{After: map[string][]Edge{}}
	if depth == 0 || r.IntN(3) == 0 {
		for i := range r.IntN(4) {
			s := Step{ID: strconv.Itoa(i)}
			if r.IntN(5) == 0 {
				s.Guard = func(context.Context) error { return errBroken }
			}
			if i > 0 && r.IntN(2) == 0 {
				s.Needs = []string{strconv.Itoa(r.IntN(i))}
			}
			p.Steps = append(p.Steps, s)
		}
		return p
	}
	parts := 2 + r.IntN(3)
	for i := range parts {
		child := drawn(r, depth-1)
		child.Name = strconv.Itoa(i)
		p.Parts = append(p.Parts, child)
	}
	for range r.IntN(5) {
		if later, earlier := r.IntN(parts), r.IntN(parts); later != earlier {
			name := strconv.Itoa(later)
			p.After[name] = append(p.After[name], Edge{strconv.Itoa(earlier), Condition(r.IntN(2))})
		}
	}
	return p
}

// reaches are the steps that the node waits for over any number of edges, or only over those that want what is first to be done.
func (n *node) reaches(onlyDone bool, seen map[*node]bool) {
	for _, before := range n.after {
		if !seen[before.node] && (!onlyDone || before.once == IsDone) {
			seen[before.node] = true
			before.node.reaches(onlyDone, seen)
		}
	}
}

func TestARandomPlanKeepsEveryOrderAndHoldsOnlyWhatNeedsWhatIsNotDone(t *testing.T) {
	ran, circles, held := 0, 0, 0
	for seed := range uint64(10000) {
		whole := drawn(rand.New(rand.NewPCG(seed, 0)), 3)
		whole.Name = "all"
		plan, err := New(whole)
		if err != nil {
			if !strings.Contains(err.Error(), "each waits for another") {
				t.Fatalf("seed %d: %v", seed, err)
			}
			circles++
			continue
		}
		ran++
		ended, at := plan.Execute(t.Context(), nil), map[string]int{}
		for i, r := range ended {
			at[r.ID] = i
		}
		var g graph
		if _, err := g.add(whole, whole.Name, ""); err != nil {
			t.Fatal(err)
		}
		for _, n := range g {
			if n.step == nil {
				continue
			}
			first, needed, hold := map[*node]bool{}, map[*node]bool{}, false
			n.reaches(false, first)
			n.reaches(true, needed)
			for before := range first {
				if before.step != nil && at[before.name] >= at[n.name] {
					t.Fatalf("seed %d: %s runs before %s", seed, n.name, before.name)
				}
			}
			for before := range needed {
				hold = hold || before.step != nil && ended[at[before.name]].State != Done
			}
			if r := ended[at[n.name]]; hold != (r.State == Held && r.Err == nil) {
				t.Fatalf("seed %d: %s ended %v, and is to be held: %t", seed, n.name, r, hold)
			}
			if hold {
				held++
			}
		}
	}
	if ran < 1000 || circles < 1000 || held < 1000 {
		t.Errorf("%d plans ran, %d had a circle and %d steps were held: too few to tell", ran, circles, held)
	}
}
