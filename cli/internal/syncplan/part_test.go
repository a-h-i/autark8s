// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"maps"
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
		After: map[string][]string{"deletes": {"a.example", "b.example"}}}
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
		"the same parts in another order": {Part{Name: "all", Parts: []Part{one(n, "x"), one(n, "y")}, After: map[string][]string{"x": {"y"}}},
			"1. y 2. x after 1"},
		"after all of a part made of parts": {Part{Name: "all", Parts: []Part{one(n, "x"), names(n)}, After: map[string][]string{"x": {"names"}}},
			"1. make a.example 2. delegate a.example after 1 3. make b.example 4. delegate b.example after 3 5. deletes after 2, 4 6. x after 5"},
		"a part made of parts after another": {Part{Name: "all", Parts: []Part{names(n), one(n, "x")}, After: map[string][]string{"names": {"x"}}},
			"1. x 2. make a.example after 1 3. delegate a.example after 2 4. make b.example after 1 5. delegate b.example after 4 6. deletes after 3, 5"},
		"between two parts of one": {Part{Name: "all", Parts: []Part{names(n), one(n, "x")}, After: map[string][]string{"x": {"names/a.example"}, "names/deletes": {"x"}}},
			"1. make a.example 2. delegate a.example after 1 3. make b.example 4. delegate b.example after 3 5. x after 2 6. deletes after 4, 5"},
		"three levels deep": {Part{Name: "all", Parts: []Part{one(n, "x"), {Name: "deep", Parts: []Part{names(n)}}}, After: map[string][]string{"x": {"deep/names/b.example"}}},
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
		"parts without steps":    {Name: "b", Parts: []Part{{Name: "one"}, {Name: "two"}}, After: map[string][]string{"two": {"one"}}},
		"parts that do not wait": {Name: "b", Parts: []Part{{Name: "one"}, {Name: "two"}}},
	} {
		t.Run(name, func(t *testing.T) {
			n := &noted{fails: "a"}
			// It is listed last, and c first, so that only the needs can give the order.
			whole := Part{Name: "all", Parts: []Part{one(n, "c"), one(n, "beside"), one(n, "a"), empty}, After: map[string][]string{"c": {"b"}, "b": {"a"}}}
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
	whole := Part{Name: "all", Parts: []Part{one(n, "c"), one(n, "beside"), {Name: "b"}}, After: map[string][]string{"c": {"b"}}}
	if got, want := listed(t, whole), "1. c 2. beside"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestAnOrderThatCannotHoldIsRefused(t *testing.T) {
	n := &noted{}
	with := func(after map[string][]string) Part {
		return Part{Name: "sync", Parts: []Part{names(n), one(n, "vms"), {Name: "none"}}, After: after}
	}
	for name, c := range map[string]struct {
		whole Part
		want  string
	}{
		"a name that is no part":           {with(map[string][]string{"vms": {"names/a.exmple"}}), `sync: "vms" waits for "names/a.exmple", which is no part of it`},
		"a name that is no part, to wait":  {with(map[string][]string{"vsm": {"names"}}), `sync: "vsm" is to wait for "names", and is no part of it`},
		"a step, which is no part":         {with(map[string][]string{"vms": {"names/a.example/make"}}), `sync: "vms" waits for "names/a.example/make", which is no part of it`},
		"one named by a part without step": {with(map[string][]string{"none": {"dns"}}), `sync: "none" waits for "dns", which is no part of it`},
		"one named further in": {Part{Name: "sync", Parts: []Part{{Name: "dns", Parts: []Part{{Name: "a"}}, After: map[string][]string{"a": {"vms"}}}, {Name: "vms"}}},
			`sync/dns: "a" waits for "vms", which is no part of it`},
		"a need that is no step": {Part{Name: "sync", Parts: []Part{{Name: "dns", Steps: []Step{{ID: "a", Needs: []string{"vms"}}}}, {Name: "vms"}}},
			`sync/dns: step "a" waits for "vms", which is no step of it`},
		"a circle":                       {with(map[string][]string{"vms": {"names"}, "names": {"vms"}}), "no step of names, vms can start: each waits for another"},
		"a circle across levels":         {with(map[string][]string{"vms": {"names"}, "names/deletes": {"vms"}}), "no step of names/deletes, vms, names can start: each waits for another"},
		"a circle of a part and its own": {with(map[string][]string{"names": {"names/deletes"}}), "no step of names, names/deletes can start: each waits for another"},
		"a circle without a step": {Part{Name: "sync", Parts: []Part{{Name: "a"}, {Name: "b"}}, After: map[string][]string{"a": {"b"}, "b": {"a"}}},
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
		After: map[string][]string{"dns/api": {"kubernetes"}, "vms": {"kubernetes", "dns/api"}, "dns/deletes": {"kubernetes", "dns/api", "vms"}},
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
	whole := Part{Name: "all", After: map[string][]string{}}
	for i := range parts {
		name := strconv.Itoa(i)
		whole.Parts = append(whole.Parts, Part{Name: name, Steps: []Step{{Title: name}}})
		if i > 0 {
			whole.After[name] = []string{strconv.Itoa(i - 1)}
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
