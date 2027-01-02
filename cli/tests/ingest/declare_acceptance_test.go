// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"maps"
	"regexp"
	"strings"
	"testing"
)

func (p ingestProject) onlyChanges(t *testing.T, run func(), files ...string) {
	t.Helper()
	before := projectTree(t, p.root)
	run()
	after := projectTree(t, p.root)
	for _, file := range files {
		path := p.path(file)
		if before[path] == after[path] {
			t.Errorf("%s did not change", file)
		}
		delete(before, path)
		delete(after, path)
	}
	if !maps.Equal(before, after) {
		for path, contents := range before {
			if after[path] != contents {
				t.Errorf("also changed or removed %s", path)
			}
		}
		for path := range after {
			if _, ok := before[path]; !ok {
				t.Errorf("also created %s", path)
			}
		}
	}
}

func inOrder(t *testing.T, out string, patterns ...string) {
	t.Helper()
	rest := out
	for _, pattern := range patterns {
		loc := regexp.MustCompile(pattern).FindStringIndex(rest)
		if loc == nil {
			t.Errorf("missing or out of order %q:\n%s", pattern, out)
			return
		}
		rest = rest[loc[1]:]
	}
}

func (p ingestProject) refusesBeforeAsking(t *testing.T, args []string, patterns ...string) {
	t.Helper()
	p.unchanged(t, func() {
		out, err := p.says(t, saysYes(), args...)
		if err == nil {
			t.Errorf("accepted %v: %s", args, out)
		}
		namesNot(t, out, regexp.QuoteMeta("[y/N]"))
		names(t, out, patterns...)
	})
}

func declaration(t *testing.T, out string, asked bool, subject string) {
	t.Helper()
	before, after, found := strings.Cut(out, "[y/N]")
	if found != asked || strings.Contains(after, "[y/N]") {
		t.Errorf("wrong number of questions:\n%s", out)
	}
	inOrder(t, before, `(?m)^\s*1\. `, subject)
	if asked && strings.TrimSpace(after) == "" {
		t.Error("no result after the question")
	}
}
