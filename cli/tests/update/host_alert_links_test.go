// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"regexp"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	alertsDir = "kubernetes/a/configs/platform-monitoring/lgtm/hosts/"
	oldPages  = "https://github.com/a-h-i/autark8s/blob/main/docs/troubleshooting/"
	newPages  = "https://autark8s.org/docs/latest/troubleshooting/"
)

var (
	alertFiles = []string{"host.yaml", "vms.yaml", "api-proxy.yaml"}
	runbookURL = regexp.MustCompile(`runbook_url: (\S+)`)
	oldLinks   = strings.NewReplacer(
		newPages+"host-boot-and-unlock/", oldPages+"host-boot-and-unlock.md",
		newPages+"host-storage/", oldPages+"host-storage.md",
		newPages+"api-unreachable/", oldPages+"api-unreachable.md",
	)
)

// freshAlerts returns the hosts' alert files a new project gets.
func freshAlerts(t *testing.T) map[string]string {
	t.Helper()
	root := newProject(t, pinned, "a")
	addLGTM(t, root, "a")
	out := map[string]string{}
	for _, f := range alertFiles {
		out[f] = read(t, root, alertsDir+f)
	}
	return out
}

// hostRulesOfV021 is host.yaml as v0.2.1 ships it, which a later release's merge carries as a base.
func hostRulesOfV021(t *testing.T) string {
	t.Helper()
	for _, step := range update.Registered()["v0.3.0"].Steps {
		if m, ok := step.(update.Merge); ok && m.Bases["v0.2.1"] != "" && strings.HasSuffix(m.Path, "/hosts/host.yaml") {
			return m.Bases["v0.2.1"]
		}
	}
	t.Fatal("v0.3.0 carries no host.yaml of v0.2.1")
	return ""
}

// alertsProject is a project made at from, with the alert files that release ships after edit.
func alertsProject(t *testing.T, from string, edit func(string) string) string {
	t.Helper()
	root := newProject(t, from, "a")
	addLGTM(t, root, "a")
	files := map[string]string{}
	for _, f := range alertFiles {
		files[alertsDir+f] = edit(oldLinks.Replace(read(t, root, alertsDir+f)))
	}
	if from == "v0.2.0" {
		files[alertsDir+"host.yaml"] = edit(oldLinks.Replace(hostRulesOfV021(t)))
	} else {
		files[alertsDir+"host.yaml"] = edit(hostAlertsMerge(t).Bases["v0.0.1"])
	}
	commitFiles(t, root, files)
	return root
}

func updateToV021(t *testing.T, root, from string) {
	t.Helper()
	list := releases("v0.2.0", "v0.2.1")
	if from != "v0.2.0" {
		list = releases(from, "v0.2.0", "v0.2.1")
	}
	res, err := runUpdate(t, root, update.Options{Releases: list, Snapshots: update.Registered(), Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
}

func unedited(s string) string { return s }

func TestANewProjectsHostAlertsLinkToTheWebsite(t *testing.T) {
	t.Parallel()
	links := 0
	for f, content := range freshAlerts(t) {
		for _, m := range runbookURL.FindAllStringSubmatch(content, -1) {
			links++
			if !strings.HasPrefix(m[1], newPages) {
				t.Errorf("%s links to %s", f, m[1])
			}
		}
	}
	if links == 0 {
		t.Fatal("no host alert has a runbook link")
	}
}

func TestAnUneditedProjectUpdatedToV021HasANewProjectsHostAlerts(t *testing.T) {
	t.Parallel()
	want := freshAlerts(t)
	want["host.yaml"] = hostRulesOfV021(t)
	for _, from := range []string{"v0.1.1", "v0.2.0"} {
		t.Run(from, func(t *testing.T) {
			root := alertsProject(t, from, unedited)
			updateToV021(t, root, from)
			for _, f := range alertFiles {
				if got := read(t, root, alertsDir+f); got != want[f] {
					t.Errorf("%s:\n%s\nwant:\n%s", f, got, want[f])
				}
			}
		})
	}
}

func TestAnAdoptersThresholdAndAlertAreKeptWhenTheLinksMove(t *testing.T) {
	t.Parallel()
	own := "        - alert: AdoptersOwnAlert\n          expr: vector(1)\n"
	thresholds := strings.NewReplacer(`{state="failed"} > 0`, `{state="failed"} > 1`, "storage_pool_state != 2", "storage_pool_state != 3", `up{job="api-proxy"} == 0`, `up{job="api-proxy"} < 1`)
	edit := func(s string) string { return thresholds.Replace(s) + own }
	want := freshAlerts(t)
	want["host.yaml"] = hostRulesOfV021(t)
	for f, content := range want {
		if thresholds.Replace(content) == content {
			t.Fatalf("%s has no threshold to edit", f)
		}
	}
	root := alertsProject(t, "v0.2.0", edit)

	updateToV021(t, root, "v0.2.0")

	for _, f := range alertFiles {
		if got := read(t, root, alertsDir+f); got != edit(want[f]) {
			t.Errorf("%s:\n%s\nwant:\n%s", f, got, edit(want[f]))
		}
	}
}

func TestAnAdoptersOwnRunbookLinkIsKept(t *testing.T) {
	t.Parallel()
	own := "https://wiki.example.com/storage"
	root := alertsProject(t, "v0.2.0", func(s string) string {
		return strings.ReplaceAll(s, oldPages+"host-storage.md", own)
	})

	updateToV021(t, root, "v0.2.0")

	for _, f := range []string{"host.yaml", "vms.yaml"} {
		if got := read(t, root, alertsDir+f); !strings.Contains(got, "runbook_url: "+own+"\n") {
			t.Errorf("%s lost the adopter's link:\n%s", f, got)
		}
	}
}
