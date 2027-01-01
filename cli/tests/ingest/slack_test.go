// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"io"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

// whenAsked is a person in a terminal who does something before the answer.
type whenAsked struct {
	do     func()
	answer io.Reader
}

func (w *whenAsked) Read(p []byte) (int, error) {
	if w.do != nil {
		w.do()
		w.do = nil
	}
	return w.answer.Read(p)
}

func TestSlackKeepsAWebhookFilledInWhileItAsks(t *testing.T) {
	t.Parallel()
	p := newSlackProject(t, "prod")
	in := interact.AsTerminal(&whenAsked{answer: strings.NewReader("yes\n"), do: func() { p.set(t, slackOfMon, `["stringData"]["mon"]`, hookOf("mon")) }})
	out, err := p.slack(t, in, "add", "mon", "hosts")
	if err == nil {
		t.Error("the change is made over the other one")
	}
	names(t, out, `changed while this ran`)
	p.keepsHook(t, "mon", "prod")
}

func TestSlackRemoveFinishesOneThatWasCutShort(t *testing.T) {
	t.Parallel()
	p := newSlackProject(t, "prod", "hosts")
	config := lgtmOfMon + "generated/alertmanager/prod.yaml"
	sending := p.text(t, config)
	p.mustSlack(t, "remove", "prod", "--apply")
	writeFile(t, p.path(config), sending)
	p.mustSlack(t, "remove", "prod", "--apply")
	p.onlySends(t, "hosts")
}

func TestSlackLeavesAShorterPeriodToTheSync(t *testing.T) {
	t.Parallel()
	p := newSlackProject(t, "prod", "hosts")
	periods := lgtmOfMon + "generated/retention-patch.yaml"
	before := p.text(t, periods)
	p.retains(t, "clusters", map[string]any{"metrics": "1d"})
	p.mustSlack(t, "add", "mon", "--apply")
	p.mustSlack(t, "remove", "prod", "--apply")
	if p.text(t, periods) != before {
		t.Error("a period becomes shorter, which the command does not name")
	}
	names(t, p.syncs(t, "mon"), `deleted for good`)
}

func TestTheWayOutForAStrayWebhookWorksAsPrinted(t *testing.T) {
	t.Parallel()
	p := newSlackProject(t, "prod")
	p.set(t, slackOfMon, `["stringData"]["-old"]`, hookOf("old"))
	names(t, p.mustSlack(t, "list"), `slack remove -- -old`)
	p.mustSlack(t, "remove", "--apply", "--", "-old")
	p.keepsHook(t, "prod")
	if _, there := p.appliedSlack(t)["-old"]; there {
		t.Error("-old is still there")
	}
}

func TestSlackListRefusesANameItDoesNotHave(t *testing.T) {
	t.Parallel()
	p := newSlackProject(t)
	out, err := p.slack(t, noTerminal(), "list", "prdo")
	if err == nil {
		t.Errorf("prdo is listed: %s", out)
	}
	names(t, out, `\bprdo\b.*\bno tenant\b`, `\bprod\b`)
}

func TestTheSyncThatBringsLGTMNamesOnlyTenantsThatCanGetSlack(t *testing.T) {
	t.Parallel()
	p := newPasswordProject(t, "mon", "prod")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "prod")
	writeFile(t, p.path(ownOfProd), configOfMyOwn)
	out := p.bringsUpLGTM(t, "mon")
	names(t, out, `alerts of hosts, mon are sent nowhere`, slackAdd)
}
