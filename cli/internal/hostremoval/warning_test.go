// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval_test

import (
	"context"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// stubAnswers has every address answer, or none, until the test ends.
func stubAnswers(t *testing.T, answers bool) {
	t.Helper()
	before := hostremoval.Answers
	t.Cleanup(func() { hostremoval.Answers = before })
	hostremoval.Answers = func(context.Context, tool.Env, string) (bool, error) { return answers, nil }
}

func TestAHostWithoutVMsThatAnswersIsWarnedOf(t *testing.T) {
	for name, c := range map[string]struct {
		address string
		answers bool
		warned  bool
	}{
		"it answers":         {"address: 192.0.2.1\n", true, true},
		"it does not answer": {"address: 192.0.2.1\n", false, false},
		"its address is bad": {"address: atlas.example.org\n", true, false},
		"it has no address":  {"", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			stubAnswers(t, c.answers)
			root := projectOf(t, map[string]string{"topology/hosts/atlas.yaml": "name: atlas\n" + c.address})
			seen, err := hostremoval.Look(context.Background(), tool.Plain(root), model.Open(root), "atlas")
			if err != nil {
				t.Fatal(err)
			}
			warning := seen.Warning()
			if (warning != "") != c.warned || c.warned && !strings.Contains(warning, "still answers at 192.0.2.1") {
				t.Errorf("got %q", warning)
			}
		})
	}
}
