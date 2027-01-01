// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// folderWith is a tests/update-journey folder with the files; one whose content starts with #! is executable.
func folderWith(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	writeAll(t, filepath.Join(root, "tests/update-journey"), files)
	return filepath.Join(root, "tests/update-journey")
}

func writeAll(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(content, "#!") {
			tooltest.WriteProgram(t, path, content)
			continue
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func always(string) bool { return true }

func TestTheRouteEndsAtTheVersionInProgress(t *testing.T) {
	t.Parallel()
	folder := folderWith(t, map[string]string{"oldest-supported": "v1.0.0\n"})
	all := []string{"v1.10.0", "v1.0.0", "v1.2.0", "v2.0.0"}
	noted := func(tag string) bool { return tag != "v2.0.0" }
	for name, c := range map[string]struct {
		snapshots  []string
		unreleased []string
	}{
		"update has steps for it": {[]string{"v1.2.0", "v1.12.0", "v1.11.0"}, []string{"v1.11.0", "v1.12.0"}},
		"update has none":         {[]string{"v1.2.0"}, []string{"v1.10.1"}},
	} {
		r, err := newRoute(folder, all, noted, c.snapshots)
		if err != nil {
			t.Fatal(err)
		}
		if r.Oldest != "v1.0.0" || r.Latest != "v1.10.0" || !slices.Equal(r.Unreleased, c.unreleased) || r.Next != c.unreleased[len(c.unreleased)-1] {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestAnOldestVersionThatIsNotPublishedIsRefused(t *testing.T) {
	t.Parallel()
	folder := folderWith(t, map[string]string{"oldest-supported": "v1.1.0\n"})
	if _, err := newRoute(folder, []string{"v1.0.0", "v1.2.0"}, always, nil); err == nil || !strings.Contains(err.Error(), "v1.1.0") {
		t.Errorf("error %v", err)
	}
}

func TestManualStepsRunByVersionThenName(t *testing.T) {
	t.Parallel()
	folder := folderWith(t, map[string]string{
		"v1.10.0/01-a.sh": "#!", "v1.9.0/02-b.sh": "#!", "v1.9.0/01-c.sh": "#!", "v1.8.0/01-d.sh": "#!", "v1.11.0/01-e.sh": "#!",
	})
	r := route{Published: []string{"v1.8.0", "v1.9.0", "v1.10.0"}, Unreleased: []string{"v1.11.0"}}
	steps, err := manualSteps(folder, r)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range between(steps, "v1.8.0", "v1.10.0") {
		got = append(got, rel(folder, s))
	}
	want := []string{"tests/update-journey/v1.9.0/01-c.sh", "tests/update-journey/v1.9.0/02-b.sh", "tests/update-journey/v1.10.0/01-a.sh"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTheNewestScriptOfANameRunsInTheFirstOnesPlace(t *testing.T) {
	t.Parallel()
	folder := folderWith(t, map[string]string{
		"v1.9.0/01-move.sh": "#!", "v1.9.0/02-sync.sh": "#!", "v1.10.0/01-look.sh": "#!", "unreleased/01-move.sh": "#!", "unreleased/03-new.sh": "#!",
	})
	steps, err := manualSteps(folder, route{Published: []string{"v1.8.0", "v1.9.0", "v1.10.0"}, Unreleased: []string{"v1.10.1"}, Next: "v1.10.1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		from, to string
		want     []string
	}{
		{"v1.8.0", "v1.10.0", []string{"v1.9.0/01-move.sh", "v1.9.0/02-sync.sh", "v1.10.0/01-look.sh"}},
		{"v1.10.0", "v1.10.1", []string{"unreleased/01-move.sh", "unreleased/03-new.sh"}},
		{"v1.8.0", "v1.10.1", []string{"unreleased/01-move.sh", "v1.9.0/02-sync.sh", "v1.10.0/01-look.sh", "unreleased/03-new.sh"}},
	} {
		var got []string
		for _, s := range between(steps, c.from, c.to) {
			short, _ := filepath.Rel(folder, s)
			got = append(got, short)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s to %s: got %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestAPreparedVersionThatIsNotPublishedIsInProgress(t *testing.T) {
	t.Parallel()
	folder := folderWith(t, map[string]string{"oldest-supported": "v1.0.0\n", "v1.3.0/01-a.sh": "#!"})
	r, err := newRoute(folder, []string{"v1.0.0", "v1.2.0"}, always, nil)
	if err != nil || r.Latest != "v1.2.0" || r.Next != "v1.3.0" {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestAMisplacedManualStepIsNamed(t *testing.T) {
	t.Parallel()
	r := route{Published: []string{"v1.0.0"}, Unreleased: []string{"v1.0.1"}}
	for file, content := range map[string]string{"v1.0.0/01-a.sh": "echo", "v3.0.0/01-a.sh": "#!"} {
		_, err := manualSteps(folderWith(t, map[string]string{file: content}), r)
		if err == nil || !strings.Contains(err.Error(), "tests/update-journey/"+strings.Split(file, "/")[0]) {
			t.Errorf("%s: error %v", file, err)
		}
	}
}

func TestAProjectIsMadeByTheNewestScriptAtOrBelowItsVersion(t *testing.T) {
	t.Parallel()
	folder := folderWith(t, map[string]string{"make/v1.2.0": "#!", "make/v1.10.0": "#!"})
	for tag, want := range map[string]string{"v1.2.0": "v1.2.0", "v1.9.0": "v1.2.0", "v1.11.0": "v1.10.0"} {
		if got, err := makeScript(folder, tag); err != nil || filepath.Base(got) != want {
			t.Errorf("%s: %s, %v; want %s", tag, got, err, want)
		}
	}
	if _, err := makeScript(folder, "v1.0.0"); err == nil {
		t.Error("a version older than every script has one")
	}
}

func TestAConflictTakesTheReleasesSideAndTheAdoptersChanges(t *testing.T) {
	t.Parallel()
	for name, c := range map[string][2]string{
		"both add":                               {"a\n<<<<<<< ours\nmine\n||||||| v1\n=======\ntheirs\n>>>>>>> v2\nb\n", "a\nmine\ntheirs\nb\n"},
		"the adopter's value beside a new line":  {"<<<<<<< ours\nfor: 90m\n||||||| v1\nfor: 5m\n=======\nfor: 5m\nnew\n>>>>>>> v2\n", "for: 90m\nnew\n"},
		"the adopter adds in the middle":         {"<<<<<<< ours\nx\nmine\ny\n||||||| v1\nx\ny\n=======\nx\ny2\n>>>>>>> v2\n", "x\nmine\ny2\n"},
		"a document after rewritten lines":       {"k:\n<<<<<<< ours\n  x\n---\nown\n||||||| v1\n  x\n=======\n  x2\nnew\n>>>>>>> v2\n", "k:\n  x2\nnew\n---\nown\n"},
		"an alert and a document where both add": {"<<<<<<< ours\n    - mine\n---\nown\n||||||| v1\n=======\n  - group\n>>>>>>> v2\n", "    - mine\n  - group\n---\nown\n"},
		"a document beside a changed value":      {"<<<<<<< ours\n  for: 90m\n---\nown\n||||||| v1\n  for: 5m\n=======\n  for: 5m\n  new\n>>>>>>> v2\n", "  for: 90m\n  new\n---\nown\n"},
		"an alert after rewritten lines":         {"<<<<<<< ours\n    x\n  - mine\n||||||| v1\n    x\n=======\n    x2\n  - theirs\n>>>>>>> v2\n", "    x2\n  - mine\n  - theirs\n"},
	} {
		if got, err := resolve(c[0]); err != nil || got != c[1] {
			t.Errorf("%s: %q, %v; want %q", name, got, err, c[1])
		}
	}
	if _, err := resolve("<<<<<<< ours\na\n"); err == nil {
		t.Error("a conflict without its end is resolved")
	}
}

// starter is a project of a version; added is an alert the version has more than the first.
func starter(t *testing.T, added string) string {
	t.Helper()
	root := t.TempDir()
	rules := "kind: PrometheusRule\nmetadata:\n  name: ours\nspec:\n  groups:\n  - name: g\n    rules:\n"
	for _, name := range []string{"One", "Two", "Three", "Four"} {
		rules += "      - alert: " + name + "\n        expr: up == 0\n        # Why " + name + ".\n        for: " + map[string]string{"One": "1m", "Two": "2m", "Three": "3m", "Four": "4m"}[name] + "\n"
		if name == "Two" && added != "" {
			rules += "      - alert: " + added + "\n        expr: up == 1\n"
		}
	}
	writeAll(t, root, map[string]string{
		"rules.yaml":         rules,
		"kustomization.yaml": "# The rules.\nresources:\n  - rules.yaml\npatches:\n  - path: theirs.yaml\n", "derived.yaml": "# Generated. Don't edit.\nresources:\n  - x\n", "AGENTS.md": "# A\n\n## B\n\ntext\n",
		"app/kustomization.yaml": "# The app.\nkind: Kustomization\nresources:\n  - a.yaml\n", "own.toml": "# Tasks.\n# Two lines.\n[tasks.a]\nrun = \"a\"\n",
	})
	// Files that the versions do not ship alike.
	for _, name := range []string{"kubernetes/app/a.yaml", "kubernetes/app/b.yaml", "kubernetes/app/c.yaml", "settings.yaml", "notes.txt", "other.txt"} {
		writeAll(t, root, map[string]string{name: "name: \"a\"\nversion: v" + added + "\n"})
	}
	return root
}

func TestASeedPicksTheSameEditsAndThoseMeetARelease(t *testing.T) {
	t.Parallel()
	projects := []string{starter(t, ""), starter(t, "New"), starter(t, "New")}
	first, err := pick(7, projects)
	if err != nil {
		t.Fatal(err)
	}
	again, err := pick(7, projects)
	if err != nil {
		t.Fatal(err)
	}
	other, err := pick(8, projects)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, again) || reflect.DeepEqual(first, other) {
		t.Error("the seed does not decide the edits")
	}
	if first[0].Anchor != "      - alert: Two\n" || first[0].Place != afterItem {
		t.Errorf("no edit is beside the added alert: %v", first[0])
	}
	ways := map[string]bool{}
	for _, e := range first {
		if e.Variation {
			ways[e.Kind] = true
		}
		if e.File == "derived.yaml" {
			t.Errorf("an adopter edits a derived file: %s", e)
		}
		for _, p := range projects {
			if err := e.apply(p); err != nil {
				t.Fatal(err)
			}
			if !e.kept(p) {
				t.Errorf("%s is not in the project", e)
			}
		}
	}
	if len(ways) != 4 {
		t.Errorf("variations %v", ways)
	}
	if err := os.WriteFile(filepath.Join(projects[0], first[0].File), []byte("rules: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if first[0].kept(projects[0]) {
		t.Error("a lost edit counts as kept")
	}
}

func TestAnAlertOfOursIsPatchedAndOneOfTheAdoptersHasItsOwnFile(t *testing.T) {
	t.Parallel()
	projects := []string{starter(t, ""), starter(t, "New"), starter(t, "New")}
	shipped, err := os.ReadFile(filepath.Join(projects[2], "rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(20) {
		edits, err := pick(seed, projects)
		if err != nil {
			t.Fatal(err)
		}
		own, patches := 0, 0
		for _, e := range edits {
			if e.File == "rules.yaml" && !e.Variation {
				project := starter(t, "New")
				if err := e.apply(project); err != nil {
					t.Fatal(err)
				}
				edited, err := os.ReadFile(filepath.Join(project, "rules.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				for _, ours := range strings.SplitAfter(string(shipped), "      - alert: ")[1:] {
					if ours = strings.TrimSuffix(ours, "      - alert: "); !strings.Contains(string(edited), ours) {
						t.Errorf("seed %d edits an alert of ours in place: %s\n%s", seed, e, edited)
					}
				}
				if strings.Count(string(edited), "- alert: ") != strings.Count(string(shipped), "- alert: ") {
					t.Errorf("seed %d adds an alert to our file: %s", seed, e)
				}
			}
			if e.Place != newFile || filepath.Ext(e.File) != ".yaml" || e.Kind == "a manifest of their own" {
				continue
			}
			if !slices.ContainsFunc(edits, func(l edit) bool {
				return l.File == "kustomization.yaml" && strings.Contains(l.Text, "- "+e.File+"\n") || strings.Contains(l.Text, "- path: "+e.File+"\n")
			}) {
				t.Errorf("seed %d: no kustomization lists %s", seed, e.File)
			}
			var rule struct {
				Spec struct {
					Groups []struct {
						Rules []struct{ Alert string }
					}
				}
			}
			if strings.Contains(e.Text, "kind: PrometheusRule\n") {
				own++
				if err := yaml.Unmarshal([]byte(e.Text), &rule); err != nil || !strings.HasPrefix(rule.Spec.Groups[0].Rules[0].Alert, "Own") {
					t.Errorf("seed %d: the adopter's alert (%v):\n%s", seed, err, e.Text)
				}
				continue
			}
			patches++
			var patch []struct{ Op, Path, Value string }
			if err := errors.Join(yaml.Unmarshal([]byte(e.Text), &patch), yaml.Unmarshal(shipped, &rule)); err != nil {
				t.Fatal(err)
			}
			var group, index int
			if _, err := fmt.Sscanf(patch[0].Path, "/spec/groups/%d/rules/%d/alert", &group, &index); err != nil {
				t.Fatal(err)
			}
			list := edits[slices.IndexFunc(edits, func(l edit) bool { return strings.Contains(l.Text, "- path: "+e.File+"\n") })].Text
			if !strings.Contains(list, "      name: ours\n") || len(patch) != 2 || patch[1].Op != "replace" || patch[1].Path != fmt.Sprintf("/spec/groups/%d/rules/%d/for", group, index) {
				t.Errorf("seed %d: the patch\n%s\nlisted as\n%s", seed, e.Text, list)
			}
			if got := rule.Spec.Groups[group].Rules[index].Alert; patch[0].Op != "test" || patch[0].Value != got || got != "One" && got != "Two" {
				t.Errorf("seed %d patches %s, and the newest version has %s there", seed, patch[0].Value, got)
			}
		}
		if own == 0 || patches == 0 {
			t.Errorf("seed %d: %d alerts of the adopter's own and %d patches", seed, own, patches)
		}
	}
}

// ownDigests are the digests of a release of the test's.
func ownDigests(tag string) digests {
	return digests{Platform: digestOf("platform", tag), Modules: digestOf("modules", tag)}
}

// repository is a project of the release with the files, in git.
func repository(t *testing.T, tag string, files map[string]string) side {
	t.Helper()
	root := t.TempDir()
	writeAll(t, root, files)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return side{Root: root, Release: tag, Digests: ownDigests(tag), Open: func(root, file string) ([]byte, error) { return os.ReadFile(filepath.Join(root, file)) }}
}

func moduleSource(tag string) string {
	return "module \"a\" {\n  source = \"" + release.ModuleArtifact + "//cluster?digest=" + ownDigests(tag).Modules + "\"\n}\n"
}

func platformPin(tag string) string {
	return "spec:\n  url: " + release.PlatformArtifact + "\n  ref:\n    digest: " + ownDigests(tag).Platform + "\n"
}

func TestAPinOnAnotherDigestIsNamedThoughBothSidesHaveIt(t *testing.T) {
	t.Parallel()
	for file, content := range map[string]string{"main.tf": moduleSource("v0.9.0"), "c.yaml": platformPin("v0.9.0")} {
		got, err := compare(repository(t, "v1.1.0", map[string]string{file: content}), repository(t, "v1.0.0", map[string]string{file: content}))
		if err != nil || len(got) != 2 || !strings.HasPrefix(got[0], file) || !strings.Contains(got[0], "digest") {
			t.Errorf("%s: differences %q, %v", file, got, err)
		}
	}
}

func TestAFileForAnotherRecipientIsNamed(t *testing.T) {
	t.Parallel()
	admin, cluster := "age1"+strings.Repeat("a", 58), "age1"+strings.Repeat("c", 58)
	files := func(recipient string) map[string]string {
		return map[string]string{
			".sops.yaml":  "keys:\n  - &admin " + admin + "\n  - &cluster " + cluster + "\n",
			"s.sops.yaml": "a: one\nsops:\n  age:\n    - recipient: " + recipient + "\n",
		}
	}
	got, err := compare(repository(t, "v1.1.0", files(admin)), repository(t, "v1.0.0", files(cluster)))
	if err != nil || len(got) != 2 || !strings.HasPrefix(got[0], "s.sops.yaml") || !strings.Contains(got[0], "admin") {
		t.Errorf("differences %q, %v", got, err)
	}
}

func TestASecretsValueIsNeverShown(t *testing.T) {
	t.Parallel()
	const head = "apiVersion: v1\nkind: Secret\nmetadata:\n  name: "
	got, err := compare(repository(t, "v1.1.0", map[string]string{"s.sops.yaml": head + "one\nstringData:\n  k: hidden\n"}),
		repository(t, "v1.0.0", map[string]string{"s.sops.yaml": head + "two\nstringData:\n  l: hidden\n"}))
	if err != nil || len(got) != 4 || strings.Contains(strings.Join(got, "\n"), "hidden") {
		t.Errorf("differences %q, %v", got, err)
	}
}

func TestOrderKeysAndTheReleaseAreNoDifference(t *testing.T) {
	t.Parallel()
	recipient := func(c string) string { return "age1" + strings.Repeat(c, 58) }
	updated := repository(t, "v1.1.0", map[string]string{
		"kustomization.yaml": "resources:\n  # The b.\n  - b\n  - a\n", "rules.yaml": "rules:\n  - alert: B\n  - alert: A\n",
		"x.yaml": "tag: v1.1.0\nkey: " + recipient("a") + "\n", "s.sops.yaml": "stringData:\n  a: one\nsops:\n  age:\n    - recipient: " + recipient("a") + "\n",
		".sops.yaml": "keys:\n  - &cluster " + recipient("a") + "\n", "main.tf": moduleSource("v1.1.0"), "c.yaml": platformPin("v1.1.0"),
	})
	fresh := repository(t, "v1.0.0", map[string]string{
		"kustomization.yaml": "resources:\n  - a\n  # The b.\n  - b\n", "rules.yaml": "rules:\n  - alert: A\n  - alert: B\n",
		"x.yaml": "key: " + recipient("b") + "\ntag: v1.0.0\n", "s.sops.yaml": "stringData:\n  a: two\nsops:\n  age:\n    - recipient: " + recipient("b") + "\n",
		".sops.yaml": "keys:\n  - &cluster " + recipient("b") + "\n", "main.tf": moduleSource("v1.0.0"), "c.yaml": platformPin("v1.0.0"),
	})
	if got, err := compare(updated, fresh); err != nil || len(got) > 0 {
		t.Errorf("differences %v, %v", got, err)
	}
}

func TestEveryOtherDifferenceNamesItsFile(t *testing.T) {
	t.Parallel()
	for name, c := range map[string][2]string{
		"a pin left behind":     {"x.yaml:tag: v1.0.0\n", "x.yaml:tag: v1.0.0\n"},
		"a value":               {"x.yaml:a: 1\n", "x.yaml:a: 2\n"},
		"a comment":             {"x.yaml:# One.\na: 1\n", "x.yaml:a: 1\n"},
		"an argument's order":   {"x.yaml:args: [a, b]\n", "x.yaml:args: [b, a]\n"},
		"a line's order":        {"x.tf:a\nb\n", "x.tf:b\na\n"},
		"a setting":             {"x.toml:a = 1\n", "x.toml:a = 2\n"},
		"another tool's pin":    {"x.lock:v = \"1.1.0\"\n", "x.lock:v = \"1.0.0\"\n"},
		"a type":                {"x.yaml:a: true\n", "x.yaml:a: \"true\"\n"},
		"a number's type":       {"x.toml:a = 1\n", "x.toml:a = \"1\"\n"},
		"a key with a dot":      {"x.yaml:a.b: 1\n", "x.yaml:a:\n  b: 1\n"},
		"a comment, no space":   {"x.yaml:a: 1 #ours\n", "x.yaml:a: 1\n"},
		"a Secret's namespace":  {"x.sops.yaml:apiVersion: v1\nkind: Secret\nmetadata:\n  namespace: a\n", "x.sops.yaml:apiVersion: v1\nkind: Secret\nmetadata:\n  namespace: b\n"},
		"a Secret's type":       {"x.sops.yaml:apiVersion: v1\nkind: Secret\ntype: Opaque\n", "x.sops.yaml:apiVersion: v1\nkind: Secret\ntype: kubernetes.io/tls\n"},
		"a secret's key":        {"x.sops.yaml:a: s\n", "x.sops.yaml:b: s\n"},
		"a file that is gone":   {"y.txt:\n", "x.txt:\n"},
		"a file no one can run": {"x.sh:echo\n", "x.sh:#!echo\n"},
	} {
		files := func(s string) map[string]string {
			file, content, _ := strings.Cut(s, ":")
			return map[string]string{file: content}
		}
		got, err := compare(repository(t, "v1.1.0", files(c[0])), repository(t, "v1.0.0", files(c[1])))
		if err != nil || len(got) == 0 {
			t.Errorf("%s: no difference, %v", name, err)
		}
		for _, l := range got {
			if !strings.HasPrefix(l, "x.") && !strings.HasPrefix(l, "y.") {
				t.Errorf("%s: %q does not start with its file", name, l)
			}
		}
	}
}

func TestAHostThatIsNotListedIsRefusedAndNamed(t *testing.T) {
	t.Parallel()
	m := &machine{}
	server := httptest.NewServer(http.HandlerFunc(m.proxy))
	defer server.Close()
	proxy, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DialContext: (&net.Dialer{}).DialContext}}
	if resp, err := client.Get("https://route53.amazonaws.com/"); err == nil {
		resp.Body.Close()
		t.Error("the request went through")
	}
	if err := m.checkHosts(); err == nil || !strings.Contains(err.Error(), "route53.amazonaws.com") {
		t.Errorf("error %v", err)
	}
}

func TestStoppedAtTagReadsMiseToml(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mise.toml"), []byte("[tools.autark8s]\nversion = \"v0.2.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := stoppedAtTag(root)
	if err != nil || got != "v0.2.5" {
		t.Fatalf("got %q, err=%v; want v0.2.5", got, err)
	}
}

func TestAPinOfTheLatestReleaseIsPutBackUnlessThePinChangedMeanwhile(t *testing.T) {
	r := route{Latest: "v0.2.0", Unreleased: []string{"v0.2.1"}}
	root := t.TempDir()
	file := filepath.Join(root, "mise.toml")
	const was = "[tools.autark8s]\nversion = \"v0.2.1\"\n"
	if err := os.WriteFile(file, []byte(was), 0o644); err != nil {
		t.Fatal(err)
	}
	pinned, err := pinLatest(root, r)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), `version = "v0.2.0"`) {
		t.Fatalf("the file does not pin the latest release:\n%s", got)
	}
	if err := pinned.restore(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != was {
		t.Fatalf("the file is not put back:\n%s", got)
	}
	pinned, err = pinLatest(root, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("[tools.other]\nversion = \"1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pinned.restore(); err == nil {
		t.Error("a pin that was removed meanwhile is put back without a word")
	}
	if err := os.WriteFile(file, []byte(was), 0o644); err != nil {
		t.Fatal(err)
	}
	if pinned, err = pinLatest(root, r); err != nil {
		t.Fatal(err)
	}
	const added = "[tools.other]\nversion = \"1\"\n"
	if err := os.WriteFile(file, []byte("[tools.autark8s]\nversion = \"v0.2.0\"\n"+added), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pinned.restore(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != was+added {
		t.Errorf("a tool added beside the pin is not kept with the pin put back:\n%s", got)
	}
	const released = "[tools.autark8s]\nversion = \"v0.2.0\"\n"
	if err := os.WriteFile(file, []byte(released), 0o644); err != nil {
		t.Fatal(err)
	}
	pinned, err = pinLatest(root, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(released+"[tools.other]\nversion = \"1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pinned.restore(); err != nil {
		t.Errorf("a project with no unreleased pin may change its mise.toml: %v", err)
	}
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), "tools.other") {
		t.Errorf("the change to a file with no unreleased pin is lost:\n%s", got)
	}
}

// journeyMachine runs git as the journey does.
func journeyMachine() *machine {
	return &machine{env: append(os.Environ(), "GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com", "GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com")}
}

func TestAFaultyUpdateFailsWithAVariationOn(t *testing.T) {
	t.Parallel()
	const tag, plain = "v0.2.1", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\ndata:\n  b: \"2\"\n"
	const file = "kubernetes/a.yaml"
	replace := func(old, new string) func(string) string {
		return func(s string) string { return strings.Replace(s, old, new, 1) }
	}
	for name, c := range map[string]struct {
		variation edit
		// rewritten writes the same data another way; gone takes what was there out of the data.
		rewritten, gone func(string) string
	}{
		"no last newline": {edit{Place: noLastNewline}, func(s string) string { return s + "\n\n" }, replace(`"2"`, `"3"`)},
		"a second document": {edit{Place: atEnd, Text: "---\nkind: ConfigMap\nmetadata:\n  name: own\n"},
			replace("  name: own", "    name: own"), replace("---\nkind: ConfigMap\nmetadata:\n  name: own\n", "")},
		"other quotes": {edit{Place: instead, Anchor: "  b: \"2\"\n", Text: "  b: '2'\n", Value: `.data.b = "2"`}, replace("'2'", `"2"`), replace("'2'", "'3'")},
	} {
		c.variation.File, c.variation.Variation, c.variation.Kind = file, true, name
		lost := "lost an edit"
		if name == "no last newline" {
			lost = "differs from a new one"
		}
		for fault, want := range map[string]string{"": "", "rewritten": "", "refused": "not a kustomization", "corrupted": "differs from a new one", "gone": lost} {
			files := map[string]string{file: plain, "mise.toml": "[tools.autark8s]\nversion = \"" + tag + "\"\n"}
			updated, fresh := repository(t, tag, files).Root, repository(t, tag, files).Root
			m := journeyMachine()
			for _, root := range []string{updated, fresh} {
				if err := c.variation.apply(root); err != nil {
					t.Fatal(err)
				}
				if err := m.commit(root, "the adopter's"); err != nil {
					t.Fatal(err)
				}
			}
			// The fresh project's mise finds a sops that nothing here runs.
			cli := t.TempDir()
			writeAll(t, cli, map[string]string{"mise": "#!/bin/sh\necho /bin/false\n"})
			w := &way{name: "in one update", root: updated, legs: []leg{{tag: tag, fresh: project{root: fresh, cli: cli, release: tag}, goThere: func() ([]string, string, error) {
				raw, err := os.ReadFile(filepath.Join(updated, file))
				if err != nil {
					return nil, "", err
				}
				switch fault {
				case "refused":
					return nil, "", errors.New(file + " is not a kustomization")
				case "corrupted":
					raw = []byte(strings.Replace(string(raw), "name: a\n", "name: b\n", 1))
				case "rewritten":
					raw = []byte(c.rewritten(string(raw)))
				case "gone":
					raw = []byte(c.gone(string(raw)))
				}
				return []string{"a conflict elsewhere"}, "", os.WriteFile(filepath.Join(updated, file), raw, 0o644)
			}}}}
			err := w.travel(m, t.TempDir(), route{Unreleased: []string{tag}, Next: tag}, nil, []edit{c.variation})
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("%s, %s: error %v", name, fault, err)
			}
		}
	}
}

func TestAnArrivalThatLosesVariedContentFailsEvenWhenALaterLegPutsItBack(t *testing.T) {
	t.Parallel()
	const first, tag, plain = "v0.2.0", "v0.2.1", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\ndata:\n  b: \"2\"\n"
	const file, own = "kubernetes/a.yaml", "---\nkind: ConfigMap\nmetadata:\n  name: own\n"
	second := edit{Kind: "a second document", File: file, Place: atEnd, Text: own, Variation: true}
	quotes := edit{Kind: "other quotes", File: file, Place: instead, Anchor: "  b: \"2\"\n", Text: "  b: '2'\n", Value: `.data.b = "2"`, Variation: true}
	for name, c := range map[string]struct {
		variation edit
		old, new  string
		lost      bool
	}{
		"the document removed":    {second, own, "", true},
		"the document changed":    {second, "name: own", "name: other", true},
		"the value changed":       {quotes, "'2'", "'3'", true},
		"the key moved":           {quotes, "  b: '2'", "b: '2'", true},
		"the document reindented": {second, "  name: own", "    name: own", false},
		"quoted as before":        {quotes, "'2'", `"2"`, false},
		"a difference of its own": {second, "name: a\n", "name: z\n", false},
	} {
		files := map[string]string{file: plain, "mise.toml": "[tools.autark8s]\nversion = \"" + tag + "\"\n"}
		updated, fresh := repository(t, tag, files).Root, repository(t, tag, files).Root
		m := journeyMachine()
		for _, root := range []string{updated, fresh} {
			if err := c.variation.apply(root); err != nil {
				t.Fatal(err)
			}
			if err := m.commit(root, "the adopter's"); err != nil {
				t.Fatal(err)
			}
		}
		cli := t.TempDir()
		writeAll(t, cli, map[string]string{"mise": "#!/bin/sh\necho /bin/false\n"})
		var was []byte
		// The first leg writes another content, and the second puts back what was there.
		goThere := func(last bool) func() ([]string, string, error) {
			return func() ([]string, string, error) {
				path := filepath.Join(updated, file)
				if last {
					return []string{"a conflict elsewhere"}, "", os.WriteFile(path, was, 0o644)
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					return nil, "", err
				}
				was = raw
				return nil, "", os.WriteFile(path, []byte(strings.Replace(string(raw), c.old, c.new, 1)), 0o644)
			}
		}
		to := project{root: fresh, cli: cli, release: tag}
		w := &way{name: "by way of " + first, root: updated, legs: []leg{{tag: first, fresh: to, goThere: goThere(false)}, {tag: tag, fresh: to, goThere: goThere(true)}}}
		err := w.travel(m, t.TempDir(), route{Unreleased: []string{first, tag}, Next: tag}, nil, []edit{c.variation})
		if !c.lost && err != nil || c.lost && (err == nil || !strings.Contains(err.Error(), "the update to "+first+" lost an edit")) {
			t.Errorf("%s: error %v", name, err)
		}
	}
}

func TestAValueWithBracketsIsKeptUntilItChanges(t *testing.T) {
	t.Parallel()
	const before, line = "data:\n  - a: x\n", "    b: \"^v[0-9]\"\n"
	requotedLine, prefix, value, ok := requoted("a.yaml", line)
	if !ok {
		t.Fatalf("%q has no value to quote another way", line)
	}
	data, ok := valueLine("a.yaml", splitLines(before+line), 2, prefix, value)
	if !ok {
		t.Fatalf("%q has no data line", line)
	}
	e := edit{File: "a.yaml", Place: instead, Value: data}
	for name, c := range map[string]struct {
		text string
		kept bool
	}{
		"quoted another way":          {before + requotedLine, true},
		"its list item moved":         {"data:\n  - a: new\n  - a: x\n" + requotedLine, true},
		"changed inside the brackets": {before + strings.Replace(requotedLine, "0-9", "a-z", 1), false},
	} {
		if got := e.holds(c.text); got != c.kept {
			t.Errorf("%s: kept is %v, want %v, looking for %s", name, got, c.kept, data)
		}
	}
}

func TestWhatWasSaidBeforeAConflictIsKept(t *testing.T) {
	t.Parallel()
	root := repository(t, "v1.0.0", map[string]string{"x.txt": "<<<<<<< ours\na\n||||||| base\n=======\nb\n>>>>>>> theirs\n"}).Root
	_, out, err := settle(journeyMachine(), root,
		func() (string, error) { return "wrote it anew\n", errors.New("a conflict") },
		func() (string, error) { return "committed\n", nil })
	if err != nil || out != "wrote it anew\ncommitted\n" {
		t.Errorf("%q, %v", out, err)
	}
}

func TestAFileWithCRLFThatThisSourcesUpdateRewritesGetsLFAndIsNamed(t *testing.T) {
	t.Parallel()
	const tag, was = "v0.2.1", "# mine\nb: \"2\"\n"
	const file = "kubernetes/a.yaml"
	windows := edit{Kind: "CRLF line ends", File: file, Place: crlf, Variation: true}
	said := "wrote " + file + wroteLF + "\n"
	for name, c := range map[string]struct {
		writes, says, want string
		released           bool
	}{
		"not rewritten":            {},
		"written with LF and said": {writes: "# mine\nb: '2'\n", says: said},
		"CRLF kept":                {writes: "# mine\r\nb: '2'\r\n", says: said, want: "left CRLF"},
		"not said":                 {writes: was, want: "did not say once"},
		"said twice":               {writes: was, says: said + said, want: "did not say once"},
		"a changed value":          {writes: "# mine\nb: \"3\"\n", says: said, want: "differs from a new one"},
		"a lost comment":           {writes: "b: \"2\"\n", says: said, want: "differs from a new one"},
		"a released CLI gets LF":   {writes: was, released: true},
	} {
		files := map[string]string{file: was, "mise.toml": "[tools.autark8s]\nversion = \"" + tag + "\"\n"}
		updated, fresh := repository(t, tag, files).Root, repository(t, tag, files).Root
		m := journeyMachine()
		for _, root := range []string{updated, fresh} {
			if err := m.commit(root, "the adopter's"); err != nil {
				t.Fatal(err)
			}
		}
		cli := t.TempDir()
		writeAll(t, cli, map[string]string{"mise": "#!/bin/sh\necho /bin/false\n"})
		w := &way{name: "in one update", root: updated, legs: []leg{{tag: tag, fresh: project{root: fresh, cli: cli, release: tag}, ownCLI: !c.released, goThere: func() ([]string, string, error) {
			raw, err := os.ReadFile(filepath.Join(updated, file))
			if err != nil {
				return nil, "", err
			}
			if has := strings.Contains(string(raw), "\r\n"); has == c.released {
				return nil, "", fmt.Errorf("the file has CRLF: %t", has)
			}
			if c.writes != "" {
				writeAll(t, updated, map[string]string{file: c.writes})
			}
			return []string{"a conflict elsewhere"}, c.says, nil
		}}}}
		err := w.travel(m, t.TempDir(), route{Unreleased: []string{tag}, Next: tag}, nil, []edit{windows})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: error %v", name, err)
		}
	}
}

func TestAMissingFileIsWrittenAgainByThisSourcesUpdate(t *testing.T) {
	t.Parallel()
	const tag, was = "v0.2.1", "collections:\n  - name: a\n"
	missing := edit{Kind: "a missing file", File: restored, Place: removed, Variation: true}
	said := restored + wroteAnew
	for name, c := range map[string]struct {
		writes, says, want string
		released           bool
	}{
		"written and said":              {writes: was, says: said},
		"written otherwise":             {writes: "collections: []\n", says: said, want: "differs from a new one"},
		"not said":                      {writes: was, want: "did not say"},
		"not written":                   {says: said, want: "lost an edit"},
		"a released CLI keeps the file": {writes: was, released: true},
	} {
		files := map[string]string{restored: was, "mise.toml": "[tools.autark8s]\nversion = \"" + tag + "\"\n"}
		updated, fresh := repository(t, tag, files).Root, repository(t, tag, files).Root
		m := journeyMachine()
		for _, root := range []string{updated, fresh} {
			if err := m.commit(root, "the adopter's"); err != nil {
				t.Fatal(err)
			}
		}
		cli := t.TempDir()
		writeAll(t, cli, map[string]string{"mise": "#!/bin/sh\necho /bin/false\n"})
		w := &way{name: "in one update", root: updated, legs: []leg{{tag: tag, fresh: project{root: fresh, cli: cli, release: tag}, ownCLI: !c.released, goThere: func() ([]string, string, error) {
			_, err := os.Stat(filepath.Join(updated, restored))
			if gone := os.IsNotExist(err); gone == c.released {
				return nil, "", fmt.Errorf("the file is gone: %t", gone)
			}
			if c.writes != "" {
				writeAll(t, updated, map[string]string{restored: c.writes})
			}
			return []string{"a conflict elsewhere"}, c.says, nil
		}}}}
		err := w.travel(m, t.TempDir(), route{Unreleased: []string{tag}, Next: tag}, nil, []edit{missing})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: error %v", name, err)
		}
	}
}

func TestTheLastNewlineOfARewrittenFileDoesNotCount(t *testing.T) {
	t.Parallel()
	for after, differs := range map[string]bool{"a\nc\n": false, "a\nc\n\n": true, "a\nd\n": true} {
		updated := repository(t, "v1.0.0", map[string]string{"x.tf": after})
		updated.Ended = []string{"x.tf"}
		got, err := compare(updated, repository(t, "v1.0.0", map[string]string{"x.tf": "a\nc"}))
		if err != nil || (len(got) > 0) != differs {
			t.Errorf("%q: differences %q, %v", after, got, err)
		}
	}
}

func TestAFileOnlyTheUpdatedProjectHasIsParsed(t *testing.T) {
	t.Parallel()
	_, err := compare(repository(t, "v1.0.0", map[string]string{"x.yaml": "broken: [\n"}), repository(t, "v1.0.0", map[string]string{"y.txt": ""}))
	if err == nil || !strings.Contains(err.Error(), "x.yaml") {
		t.Errorf("error %v", err)
	}
}

func TestALineEndingNeitherHidesADifferenceNorIsLost(t *testing.T) {
	t.Parallel()
	lines := func(day string) map[string]string {
		return map[string]string{"x.txt": "exclude-newer = \"" + day + "\" # ours\n"}
	}
	got, err := compare(repository(t, "v1.0.0", lines("2026-01-01")), repository(t, "v1.0.0", lines("2026-02-02")))
	if err != nil || len(got) == 0 {
		t.Errorf("a time on a line that says more is no difference: %q, %v", got, err)
	}
	root := t.TempDir()
	const was = "version = \"v0.2.1\"\r\n"
	writeAll(t, root, map[string]string{"mise.toml": was})
	pinned, err := pinLatest(root, route{Latest: "v0.2.0", Unreleased: []string{"v0.2.1"}})
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "mise.toml")); string(raw) != "version = \"v0.2.0\"\r\n" {
		t.Errorf("pinned %q", raw)
	}
	if err := pinned.restore(); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "mise.toml")); string(raw) != was {
		t.Errorf("put back as %q", raw)
	}
}

func TestTheProvidersGoToAnEarlierVersionBesideAnAdoptersComments(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	versions, lock := "terraform {\n  required_providers {\n", ""
	for _, source := range []string{"siderolabs/talos", "dmacvicar/libvirt", "carlpett/sops"} {
		versions += "    p = {\n      source  = \"" + source + "\"\n      # Ours: a \"word\".\n      version = \"1.2.3\"\n    }\n"
		lock += "provider \"registry.opentofu.org/" + source + "\" {\n  version = \"1.2.3\"\n}\n"
	}
	writeAll(t, root, map[string]string{"tofu/clusters/a/versions.tf": versions, "tofu/clusters/a/.terraform.lock.hcl": lock})
	if err := onEarlierProviders(root); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "tofu/clusters/a/versions.tf"))
	if want := strings.ReplaceAll(versions, "1.2.3", earlier); err != nil || string(got) != want {
		t.Errorf("%v, got:\n%s\nwant:\n%s", err, got, want)
	}
}
