// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestTenantsJoinAndLeaveTheSlackWebhooksWithTheFilesThatChange(t *testing.T) {
	root := t.TempDir()
	files := model.NewFiles()
	files.Put(filepath.Join(root, "slack.sops.yaml"), []byte("stringData: { prod: https://example.com/hook }\n"))
	c := entail.SlackChange{Changed: []string{"hosts", "prod"}, Files: files}
	create := output.Change{Action: output.Add, Kind: output.File, Name: "slack.sops.yaml"}
	for name, test := range map[string]struct {
		part   func(string, entail.SlackChange, func(model.Saved)) syncplan.Part
		fields []output.Field
	}{
		"join":  {SlackPlaces, []output.Field{{Is: output.Known("hosts")}, {Is: output.Known("prod")}}},
		"leave": {NoSlack, []output.Field{{Was: output.Known("hosts")}, {Was: output.Known("prod")}}},
	} {
		plan, err := syncplan.New(test.part(root, c, func(model.Saved) {}))
		if err != nil {
			t.Fatal(err)
		}
		want := []output.Change{create, {Action: output.Update, Kind: output.List, Name: "the Slack webhooks", Fields: test.fields}}
		if got := plan.Steps()[0].Changes; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: shows %+v, want %+v", name, got, want)
		}
	}
}

func TestOnlyAWebhookThatIsReadMakesThePushWaitForTheSync(t *testing.T) {
	for name, c := range map[string]struct {
		cut  []string
		want string
	}{
		"one":     {[]string{"prod"}, "if you push before that sync, prod has no Alertmanager until you push the sync"},
		"two":     {[]string{"hosts", "prod"}, "if you push before that sync, hosts and prod have no Alertmanager until you push the sync"},
		"none is": {nil, ""},
	} {
		want := []output.Part{output.Next{{Command: "autark8s cluster sync mon"}, {Action: "commit and push"}}}
		if c.want != "" {
			want = append(want, output.Message{Warning: true, Text: c.want})
		}
		if got := NoSlackNext(entail.SlackChange{Slack: entail.Slack{Ingest: "mon"}, Cut: c.cut}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}
