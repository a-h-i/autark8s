// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"reflect"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/output"
)

func TestWhatAComponentNeedsIsSaidBeforeThePush(t *testing.T) {
	got := NextForComponent(component.Guidance{
		Secrets: []component.Secret{{File: "kubernetes/ci/apps/a/s3.sops.yaml", Name: "a/s3", Keys: "id key"}},
		Changes: []component.Change{{File: "kubernetes/ci/apps/a/size.yaml", What: "the volume's size"}},
	})
	want := output.Next{
		{Action: "add the Secret a/s3", Command: "autark8s secret new kubernetes/ci/apps/a/s3.sops.yaml id key --k8s-secret a/s3"},
		{Action: "in kubernetes/ci/apps/a/size.yaml, set the volume's size"},
		{Action: "commit and push, and Flux applies it"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("says %+v, want %+v", got, want)
	}
}
