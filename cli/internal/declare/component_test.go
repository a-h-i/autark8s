// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"reflect"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestWhatAComponentNeedsIsSaidBeforeThePush(t *testing.T) {
	next := syncplan.Message{Text: "next: commit and push, and Flux applies it"}
	change := component.Change{File: "kubernetes/ci/apps/a/size.yaml", What: "the volume's size"}
	for name, c := range map[string]struct {
		todo component.Guidance
		want []syncplan.Message
	}{
		"nothing": {want: []syncplan.Message{next}},
		"a value alone": {component.Guidance{Changes: []component.Change{change}}, []syncplan.Message{
			{Text: "before you push:", Lines: []string{"  change  kubernetes/ci/apps/a/size.yaml: the volume's size"}}, next}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := NextForComponent(c.todo); !reflect.DeepEqual(got, c.want) {
				t.Errorf("says %+v, want %+v", got, c.want)
			}
		})
	}
}
