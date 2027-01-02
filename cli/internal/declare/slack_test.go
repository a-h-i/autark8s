// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestOnlyAWebhookThatIsReadMakesThePushWaitForTheSync(t *testing.T) {
	for name, c := range map[string]struct {
		cut  []string
		want string
	}{
		"one":     {[]string{"prod"}, "Run autark8s cluster sync mon before you push. If you push first, prod has no Alertmanager until you push the sync."},
		"two":     {[]string{"hosts", "prod"}, "Run autark8s cluster sync mon before you push. If you push first, hosts, prod have no Alertmanager until you push the sync."},
		"none is": {nil, "next: `autark8s cluster sync mon`, which makes the files that follow, then commit and push"},
	} {
		if got := NoSlackNext(entail.SlackChange{Slack: entail.Slack{Ingest: "mon"}, Cut: c.cut}).Text; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
