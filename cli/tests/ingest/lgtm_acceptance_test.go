// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The acceptance tests of LGTM coming to the ingest's cluster, as the maintainer approved its scenarios. The update's are in
// mise-tasks/tests/manage-projects/lgtm-update-acceptance.
// They read what the commands say, the project's files and what kustomize builds of them.

// What the stack waits for, each by the name its line has.
const (
	theGateway    = "infra:envoy-gateway"
	theStoresKey  = "observability-s3.sops.yaml"
	grafanasKey   = "grafana-oidc.sops.yaml"
	theSwitch     = "alertmanager-dead-mans-switch.sops.yaml"
	theList       = "ingest-htpasswd.sops.yaml"
	theStore      = "object-storage.yaml"
	theStoreRoute = "object-storage-egress.yaml"
)

// What the starter has for the object store, and what a person puts there.
const (
	startersEndpoint, myEndpoint         = "s3.region-1.example.com", "objects.example.net"
	startersBucketPrefix, myBucketPrefix = "example-observability-", "acme-"
)

const (
	storeSecret, grafanaSecret, switchSecret = "lgtm/observability-s3", "lgtm/grafana-oidc", "lgtm/alertmanager-dead-mans-switch"

	syncMon = "autark8s cluster sync mon"

	kustomizationHead = "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\n"
)

func appsOf(cluster string) string { return "kubernetes/" + cluster + "/apps/kustomization.yaml" }
func alertsOf(cluster string) string {
	return "kubernetes/" + cluster + "/configs/platform-monitoring/kustomization.yaml"
}
func lgtmOf(cluster string) string { return "kubernetes/" + cluster + "/apps/lgtm/" }
func rulesOf(cluster string) string {
	return "kubernetes/" + cluster + "/configs/platform-monitoring/lgtm/"
}

// bringsUpLGTM gives the cluster, the project's stated ingest, its stack by the steps of scenario 1, and returns what the sync that lists
// it says. In a project where no writer has a password, it makes the list of the ingest's users by hand.
func (p ingestProject) bringsUpLGTM(t *testing.T, cluster string) string {
	t.Helper()
	p.hasGateway(t, cluster)
	p.hasFolder(t, cluster, p.syncs(t, cluster))
	p.fillsIn(t, cluster)
	out := p.syncs(t, cluster)
	if !p.there(lgtmOf(cluster) + theList) {
		p.makes(t, lgtmOf(cluster)+theList, "lgtm/ingest-htpasswd", ".htpasswd")
		out = p.syncs(t, cluster)
	}
	if apps, alerts := p.lines(t, cluster); apps != 1 || alerts != 1 {
		t.Fatalf("a sync does not list the stack of %s, whose folder is filled in: %d lines in its apps, %d in its alerts\n%s", cluster, apps, alerts, out)
	}
	return out
}

// hasGateway gives the cluster the shared gateway, where it has none.
func (p ingestProject) hasGateway(t *testing.T, cluster string) {
	t.Helper()
	if !slices.ContainsFunc(listed(t, filepath.Dir(p.path(p.own(cluster)))), func(entry string) bool { return strings.HasSuffix(entry, "autark8s/controllers/envoy-gateway") }) {
		p.must(t, "cluster", "component", "add", cluster, theGateway, "--apply")
	}
}

func (p ingestProject) there(file string) bool {
	_, err := os.Stat(p.path(file))
	return err == nil
}

// hasFolder stops the test unless the stack's folder is there, with its alert rules; out is what the command said that writes it.
func (p ingestProject) hasFolder(t *testing.T, cluster, out string) {
	t.Helper()
	for _, file := range []string{lgtmOf(cluster) + "kustomization.yaml", lgtmOf(cluster) + theStore, rulesOf(cluster) + "kustomization.yaml"} {
		if !p.there(file) {
			t.Fatalf("no command wrote %s, of the folder of the stack of %s:\n%s", file, cluster, out)
		}
	}
}

func (p ingestProject) hasNoFolder(t *testing.T, cluster string) {
	t.Helper()
	for _, folder := range []string{lgtmOf(cluster), rulesOf(cluster)} {
		if p.there(folder) {
			t.Errorf("%s is there", folder)
		}
	}
}

// fillsIn does what the starter's folder leaves to a person: the object store, and the secrets that are not there.
func (p ingestProject) fillsIn(t *testing.T, cluster string) {
	t.Helper()
	p.puts(t, cluster, startersEndpoint, myEndpoint, startersBucketPrefix, myBucketPrefix)
	for file, secret := range map[string]struct {
		name string
		keys []string
	}{
		theStoresKey: {storeSecret, []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"}},
		grafanasKey:  {grafanaSecret, []string{"client-secret"}},
		theSwitch:    {switchSecret, []string{"url"}},
	} {
		if !p.there(lgtmOf(cluster) + file) {
			p.makes(t, lgtmOf(cluster)+file, secret.name, secret.keys...)
		}
	}
}

// puts replaces texts in the two files of the object store, each old one followed by its new one.
func (p ingestProject) puts(t *testing.T, cluster string, oldAndNew ...string) {
	t.Helper()
	for _, file := range []string{theStore, theStoreRoute} {
		p.replaces(t, lgtmOf(cluster)+file, oldAndNew...)
	}
}

func (p ingestProject) replaces(t *testing.T, file string, oldAndNew ...string) {
	t.Helper()
	raw, err := os.ReadFile(p.path(file))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, p.path(file), strings.NewReplacer(oldAndNew...).Replace(string(raw)))
}

// makes writes a Secret's file as a person does, each key with a value.
func (p ingestProject) makes(t *testing.T, file, name string, keys ...string) {
	t.Helper()
	p.must(t, append([]string{"secret", "new", "--k8s-secret", name, file}, keys...)...)
	for _, key := range keys {
		p.set(t, file, `["stringData"]["`+key+`"]`, "throwaway")
	}
}

func (p ingestProject) deletes(t *testing.T, file string) {
	t.Helper()
	if err := os.Remove(p.path(file)); err != nil {
		t.Fatal(err)
	}
}

// lines are how often the cluster lists the stack itself: in its apps, and in its alerts.
func (p ingestProject) lines(t *testing.T, cluster string) (apps, alerts int) {
	t.Helper()
	count := func(file string) (n int) {
		entries, _ := readYAML(t, p.path(file))["resources"].([]any)
		for _, entry := range entries {
			if path, _ := entry.(string); filepath.Clean(path) == "lgtm" {
				n++
			}
		}
		return n
	}
	return count(appsOf(cluster)), count(alertsOf(cluster))
}

func (p ingestProject) hasLines(t *testing.T, cluster string, wantApps, wantAlerts int) {
	t.Helper()
	if apps, alerts := p.lines(t, cluster); apps != wantApps || alerts != wantAlerts {
		t.Errorf("%s lists the stack %d times in its apps and %d in its alerts, want %d and %d", cluster, apps, alerts, wantApps, wantAlerts)
	}
}

// takesLineOut takes the stack out of a kustomization, by hand.
func (p ingestProject) takesLineOut(t *testing.T, file string) {
	t.Helper()
	p.edit(t, file, func(k map[string]any) {
		entries, _ := k["resources"].([]any)
		k["resources"] = slices.DeleteFunc(entries, func(entry any) bool { return entry == "lgtm" })
	})
}

// built is what kustomize makes of a folder of the project, with the platform's files beside the project's, as Flux has them.
func (p ingestProject) built(t *testing.T, folder string) string {
	t.Helper()
	tree := t.TempDir()
	if err := os.CopyFS(filepath.Join(tree, "kubernetes"), os.DirFS(p.path("kubernetes"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.Getenv("AUTARK8S_PLATFORM"), filepath.Join(tree, "kubernetes/autark8s")); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("kustomize", "build", filepath.Join(tree, folder))
	var problem strings.Builder
	build.Stderr = &problem
	out, err := build.Output()
	if err != nil {
		t.Errorf("%s does not build: %v\n%s", folder, err, strings.ReplaceAll(problem.String(), tree, "."))
	}
	return string(out)
}

func (p ingestProject) builtApps(t *testing.T, cluster string) string {
	t.Helper()
	return p.built(t, "kubernetes/"+cluster+"/apps")
}

// isUp holds that the cluster lists its stack once and builds with it, runs its own Alloy, and has these users and clusters.
func (p ingestProject) isUp(t *testing.T, cluster string, users, clusters []string) {
	t.Helper()
	p.hasLines(t, cluster, 1, 1)
	if apps := p.builtApps(t, cluster); !strings.Contains(apps, "name: mimir\n") {
		t.Errorf("the apps of %s build without the stack", cluster)
	}
	p.built(t, "kubernetes/"+cluster+"/configs/platform-monitoring")
	p.runs(t, cluster, localAlloy)
	var got []string
	for line := range strings.Lines(p.opened(t, lgtmOf(cluster)+theList, `["stringData"][".htpasswd"]`)) {
		user, _, _ := strings.Cut(line, ":")
		got = append(got, user)
	}
	slices.Sort(got)
	if !slices.Equal(got, slices.Sorted(slices.Values(users))) {
		t.Errorf("the list of the ingest %s has the users %v, want %v", cluster, got, users)
	}
	if got := p.stackOf(t, cluster).clusters; !slices.Equal(got, slices.Sorted(slices.Values(clusters))) {
		t.Errorf("Grafana of %s queries the clusters %v, want %v", cluster, got, clusters)
	}
}

var writtenLine = regexp.MustCompile(`^\s*(would )?(created?|changed?|removed?) `)

// asksFor are the things the output says the stack waits for, by the first that each line names. A line on a file written is none.
func asksFor(out string) []string {
	asked := map[string]bool{}
	for line := range strings.Lines(out) {
		if writtenLine.MatchString(line) {
			continue
		}
		first, at := "", len(line)
		for _, thing := range []string{theGateway, theStoresKey, grafanasKey, theSwitch, theList, theStore, theStoreRoute} {
			if i := strings.Index(line, thing); i >= 0 && i < at {
				first, at = thing, i
			}
		}
		if first != "" {
			asked[first] = true
		}
	}
	return slices.Sorted(maps.Keys(asked))
}

func asks(t *testing.T, who, out string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := asksFor(out); !slices.Equal(got, want) {
		t.Errorf("%s names %v as missing, want %v:\n%s", who, got, want, out)
	}
}

// namesNot holds that no part of the output matches a pattern.
func namesNot(t *testing.T, out string, patterns ...string) {
	t.Helper()
	for _, pattern := range patterns {
		if found := regexp.MustCompile(pattern).FindString(out); found != "" {
			t.Errorf("says %q:\n%s", found, out)
		}
	}
}

// newWaitingProject is a project whose ingest is its cluster mon, which waits for its stack with everything filled in but the list of
// the ingest's users, which the next sync makes. Its cluster prod has a password.
func newWaitingProject(t *testing.T) ingestProject {
	t.Helper()
	p := newPasswordProject(t, "mon", "prod")
	p.hasGateway(t, "mon")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "prod")
	p.hasFolder(t, "mon", p.syncs(t, "mon"))
	p.fillsIn(t, "mon")
	p.hasLines(t, "mon", 0, 0)
	return p
}

// newLGTMProject is that project once its stack is listed.
func newLGTMProject(t *testing.T) ingestProject {
	t.Helper()
	p := newPasswordProject(t, "mon", "prod")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "prod")
	p.bringsUpLGTM(t, "mon")
	return p
}

// Scenario 1: stating the ingest brings its stack.
func TestLGTMAcceptanceStatingTheIngestBringsIt(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("flux-operator"); err != nil {
		t.Skip("flux-operator is not installed")
	}
	p := newPasswordProject(t, "mon", "prod")
	p.hasGateway(t, "mon")
	p.retains(t, "clusters", map[string]any{"logs": "7d"})
	set := []string{"observability", "set", "--cluster", "mon", "--apply"}
	isUp := func(t *testing.T, p ingestProject) {
		t.Helper()
		p.isUp(t, "mon", []string{"hosts", "prod"}, []string{"mon", "prod"})
		p.accepts(t, map[string]string{"prod": p.passwordOf(t, "prod"), "hosts": p.hostsPassword(t)})
		p.knows(t, "mon", "prod")
		p.inForce(t).keep(t, []string{"mon", "prod"}, map[string]kept{"clusters": {"logs": "7d"}})
		p.unchanged(t, func() { asks(t, "the next sync", p.syncs(t, "mon")) })
		p.passesCheck(t)
	}

	out := p.must(t, set...)
	p.hasFolder(t, "mon", out)
	p.hasLines(t, "mon", 0, 0)
	p.runs(t, "mon", noAlloy)
	asks(t, "observability set", out, theStoresKey, grafanasKey, theSwitch, theStore, theStoreRoute)

	p.fillsIn(t, "mon")
	t.Run("the folder was filled in before the ingest was stated", func(t *testing.T) {
		p := p.copied(t)
		p.must(t, "observability", "unset", "--apply")
		p.hasLines(t, "mon", 0, 0)
		asks(t, "observability set", p.must(t, set...))
		isUp(t, p)
	})
	asks(t, "the sync that lists the stack", p.syncs(t, "mon"))
	isUp(t, p)
}

// Scenario 1, choice 7: a cluster that adds to its own Alloy can be the ingest once its stack can be listed.
func TestLGTMAcceptanceAnAdditionToAlloy(t *testing.T) {
	t.Parallel()
	t.Run("before the folder is filled in", func(t *testing.T) {
		t.Parallel()
		p := newPasswordProject(t, "mon", "prod")
		p.hasGateway(t, "mon")
		p.hasIngest(t, map[string]any{"cluster": "prod"}, "mon")
		p.hasOwnFilter(t, "mon")
		p.unchanged(t, func() {
			out, err := p.says(t, noTerminal(), "observability", "set", "--cluster", "mon", "--apply")
			if err == nil {
				t.Errorf("takes an ingest whose Alloy goes, with an addition to it:\n%s", out)
			}
			names(t, out, `\bmon\b`, ownFilter)
			namesNot(t, out, `component add`)
		})
	})
	t.Run("once it is filled in", func(t *testing.T) {
		t.Parallel()
		p := newWaitingProject(t)
		p.hasOwnFilter(t, "mon")
		p.syncs(t, "mon")
		p.hasLines(t, "mon", 1, 1)
		p.runs(t, "mon", localAlloy)
	})
}

// Scenario 2: a stack that waits breaks nothing and says what it waits for.
func TestLGTMAcceptanceAWaitingStack(t *testing.T) {
	project := newWaitingProject(t)
	apps := project.builtApps(t, "mon")
	remade := func(t *testing.T, p ingestProject, keys ...string) {
		t.Helper()
		p.deletes(t, lgtmOfMon+theStoresKey)
		p.makes(t, lgtmOfMon+theStoresKey, storeSecret, keys...)
	}
	for name, c := range map[string]struct {
		given func(*testing.T, ingestProject)
		waits string
		names []string
		not   []string // what the output has no word of
		fails string   // the one check that fails
	}{
		"the gateway": {
			given: func(t *testing.T, p ingestProject) {
				p.edit(t, p.own("mon"), func(k map[string]any) { takesOut(k, "resources", "envoy-gateway") })
			},
			waits: theGateway, names: []string{`autark8s cluster component add mon infra:envoy-gateway`},
		},
		"the file of the object store's key": {
			given: func(t *testing.T, p ingestProject) { p.deletes(t, lgtmOfMon+theStoresKey) },
			waits: theStoresKey, names: []string{`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `autark8s secret new`},
		},
		"a value in that file": {
			given: func(t *testing.T, p ingestProject) {
				p.deletes(t, lgtmOfMon+theStoresKey)
				p.must(t, "secret", "new", "--k8s-secret", storeSecret, lgtmOfMon+theStoresKey, "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY")
				p.set(t, lgtmOfMon+theStoresKey, `["stringData"]["AWS_ACCESS_KEY_ID"]`, "throwaway")
			},
			waits: theStoresKey, names: []string{`AWS_SECRET_ACCESS_KEY`, `sops edit`}, not: []string{`AWS_ACCESS_KEY_ID`}, fails: "sops-encrypted",
		},
		"the right keys in that file": {
			given: func(t *testing.T, p ingestProject) { remade(t, p, "access_key", "secret_key") },
			waits: theStoresKey, names: []string{`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`},
		},
		"one bucket": {
			given: func(t *testing.T, p ingestProject) {
				p.replaces(t, lgtmOfMon+theStore, myBucketPrefix+"loki", startersBucketPrefix+"loki")
			},
			waits: theStore, names: []string{`S3_BUCKET_LOKI`}, not: []string{`S3_BUCKET_MIMIR`, `S3_BUCKET_TEMPO`, `S3_ENDPOINT`, `S3_REGION`},
		},
		"the endpoint": {
			given: func(t *testing.T, p ingestProject) { p.replaces(t, lgtmOfMon+theStore, myEndpoint, startersEndpoint) },
			waits: theStore, names: []string{`S3_ENDPOINT`}, not: []string{`S3_BUCKET_`, `S3_REGION`},
		},
		"the endpoint in the egress policy": {
			given: func(t *testing.T, p ingestProject) {
				p.replaces(t, lgtmOfMon+theStoreRoute, myEndpoint, startersEndpoint)
			},
			waits: theStoreRoute,
		},
		"the dead man's switch's secret": {
			given: func(t *testing.T, p ingestProject) { p.deletes(t, lgtmOfMon+theSwitch) },
			waits: theSwitch, names: []string{`\burl\b`, `autark8s secret new`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			c.given(t, p)
			var out string
			p.unchanged(t, func() { out = p.syncs(t, "mon") })
			p.hasLines(t, "mon", 0, 0)
			if p.builtApps(t, "mon") != apps {
				t.Error("the apps of mon are not as before")
			}
			asks(t, "the sync", out, c.waits)
			names(t, out, c.names...)
			namesNot(t, out, c.not...)

			said, err := p.check()
			if failed := regexp.MustCompile(`checks failed: (.*)`).FindStringSubmatch(said); c.fails == "" && err != nil || c.fails != "" && (failed == nil || failed[1] != c.fails) {
				t.Errorf("autark8s check fails on %q, want %q: %v\n%s", failed, c.fails, err, said)
			}
			// A check has no key, so it may say of the list too that an admin makes it.
			got := slices.DeleteFunc(asksFor(said), func(thing string) bool { return thing == theList })
			if !slices.Equal(got, []string{c.waits}) {
				t.Errorf("autark8s check names %v as missing, want %s:\n%s", got, c.waits, said)
			}
		})
	}

	t.Run("a key that opens the writers' passwords", func(t *testing.T) {
		p := project.copied(t)
		admin := keyless(t)
		p.unchanged(t, func() {
			out := p.syncs(t, "mon")
			asks(t, "the sync", out, theList)
			names(t, out, `(?i)\badmin\b`, syncMon)
			said, err := p.check()
			if err != nil {
				t.Errorf("autark8s check: %s", said)
			}
			asks(t, "autark8s check", said, theList)
			names(t, said, syncMon)
		})
		p.hasLines(t, "mon", 0, 0)
		admin()
		p.syncs(t, "mon")
		p.isUp(t, "mon", []string{"prod"}, []string{"mon", "prod"})
	})
	t.Run("any writer's password", func(t *testing.T) {
		p := newPasswordProject(t, "mon")
		p.hasGateway(t, "mon")
		p.hasIngest(t, map[string]any{"cluster": "mon"})
		p.hasFolder(t, "mon", p.syncs(t, "mon"))
		p.fillsIn(t, "mon")
		p.unchanged(t, func() {
			out := p.syncs(t, "mon")
			asks(t, "the sync", out, theList)
			names(t, out, `(?i)\bpassword\b`, `autark8s host configure`)
		})
		p.hasLines(t, "mon", 0, 0)
		p.passesCheck(t)
		stubPlaybook(t)
		p.must(t, "host", "configure", "host-1", "--apply")
		p.syncs(t, "mon")
		p.isUp(t, "mon", []string{"hosts"}, []string{"mon"})
	})
}

// Scenario 2, and its table of what the stack waits for: what does not hold it back.
func TestLGTMAcceptanceWhatIsNotWaitedFor(t *testing.T) {
	t.Parallel()
	project := newWaitingProject(t)
	for name, given := range map[string]func(*testing.T, ingestProject){
		"the switch, taken out of my list": func(t *testing.T, p ingestProject) {
			p.deletes(t, lgtmOfMon+theSwitch)
			p.edit(t, lgtmOfMon+"kustomization.yaml", func(k map[string]any) { takesOut(k, "resources", theSwitch) })
		},
		"a tenant without a Slack webhook": func(t *testing.T, p ingestProject) {
			p.hasSlack(t, "mon", map[string]string{"prod": ""})
			p.edit(t, lgtmOfMon+"kustomization.yaml", func(k map[string]any) { appendTo(k, "resources", filepath.Base(slackOfMon)) })
		},
		"a gateway in a folder of my own": func(t *testing.T, p ingestProject) {
			p.edit(t, p.own("mon"), func(k map[string]any) {
				takesOut(k, "resources", "envoy-gateway")
				appendTo(k, "resources", "mine")
			})
			writeFile(t, p.path("kubernetes/mon/controllers/mine/kustomization.yaml"), kustomizationHead+"resources:\n  - ../../../autark8s/controllers/envoy-gateway\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			given(t, p)
			asks(t, "the sync", p.syncs(t, "mon"))
			p.isUp(t, "mon", []string{"prod"}, []string{"mon", "prod"})
		})
	}
	t.Run("the sign-in's values and the switch's host, which are named", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.deletes(t, lgtmOfMon+theSwitch)
		names(t, p.syncs(t, "mon"), `operator-oidc-vars\.yaml`, `alertmanager-egress\.yaml`)
	})
}

// Scenario 3: the commands write the folder, and never over a file of mine.
func TestLGTMAcceptanceWhichCommandWritesTheFolder(t *testing.T) {
	t.Parallel()
	// The files of both clusters are in line, but for the folder.
	project := newPasswordProject(t, "mon", "prod")
	project.hasGateway(t, "mon")
	project.hasIngest(t, map[string]any{"cluster": "mon"}, "prod", "mon")
	for _, folder := range []string{lgtmOfMon, rulesOf("mon")} {
		if err := os.RemoveAll(project.path(folder)); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"cluster", "sync", "mon"},
		{"cluster", "signal", "add", "mon", "traces"},
		{"cluster", "signal", "remove", "mon", "audit"},
		{"observability", "set", "--cluster", "mon"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			p.unchanged(t, func() {
				if out, err := p.says(t, saysNo(), args...); err != nil {
					t.Errorf("no: %s", out)
				}
			})
			out, err := p.says(t, saysYes(), args...)
			if err != nil {
				t.Fatalf("yes: %s", out)
			}
			if args[1] == "signal" {
				p.hasNoFolder(t, "mon")
				out = p.syncs(t, "mon")
			}
			p.hasFolder(t, "mon", out)
			p.hasLines(t, "mon", 0, 0)
		})
	}
	t.Run("cluster sync mon --files-only", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.hasFolder(t, "mon", p.syncs(t, "mon"))
	})
	t.Run("the sync after cluster add mon, the ingest stated first", func(t *testing.T) {
		t.Parallel()
		p := newPasswordProject(t, "prod")
		p.hasIngest(t, map[string]any{"cluster": "mon"})
		p.must(t, ingestClusterArgs("mon")...)
		p.hasFolder(t, "mon", p.syncs(t, "mon"))
		p.hasLines(t, "mon", 0, 0)
	})
	for name, run := range map[string]func(ingestProject) (string, error){
		"cluster sync mon --check": func(p ingestProject) (string, error) {
			return p.says(t, noTerminal(), "cluster", "sync", "mon", "--check")
		},
		"autark8s check": ingestProject.check,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			p.unchanged(t, func() {
				out, err := run(p)
				if err == nil {
					t.Errorf("passes without the folder:\n%s", out)
				}
				names(t, out, syncMon)
			})
		})
	}
	t.Run("a secret made beforehand", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.makes(t, lgtmOfMon+theStoresKey, storeSecret, "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY")
		secret := p.text(t, lgtmOfMon+theStoresKey)
		out := p.syncs(t, "mon")
		p.hasFolder(t, "mon", out)
		if p.text(t, lgtmOfMon+theStoresKey) != secret {
			t.Error("the secret is not as I made it")
		}
		asks(t, "the sync", out, grafanasKey, theSwitch, theStore, theStoreRoute)
	})
}

// Scenario 3: the commands for another cluster neither write mon's folder nor list its stack, and none writes over a file of mine.
func TestLGTMAcceptanceTheFolderIsMine(t *testing.T) {
	t.Parallel()
	project := newWaitingProject(t)
	ofProd := [][]string{
		{"cluster", "sync", "prod", "--files-only"},
		{"cluster", "signal", "add", "prod", "traces", "--apply"},
		{"cluster", "signal", "remove", "prod", "audit", "--apply"},
		ingestClusterArgs("later"),
	}
	for _, args := range ofProd {
		t.Run(strings.Join(args[:3], " "), func(t *testing.T) {
			t.Parallel()
			filled := project.copied(t)
			filled.must(t, args...)
			filled.hasLines(t, "mon", 0, 0)

			without := project.copied(t)
			for _, folder := range []string{lgtmOfMon, rulesOf("mon")} {
				if err := os.RemoveAll(without.path(folder)); err != nil {
					t.Fatal(err)
				}
			}
			without.must(t, args...)
			without.hasNoFolder(t, "mon")
		})
	}
	t.Run("a file I changed, one I took out, and one that is gone", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.deletes(t, lgtmOfMon+"mimir-from-radar.yaml")
		p.edit(t, lgtmOfMon+"kustomization.yaml", func(k map[string]any) { takesOut(k, "resources", "mimir-from-radar.yaml") })
		p.deletes(t, lgtmOfMon+"tempo-patch.yaml")
		_, mine := p.filesOfMon(t)
		for _, args := range [][]string{
			{"cluster", "sync", "mon", "--files-only"},
			{"observability", "set", "--cluster", "mon", "--apply"},
			{"cluster", "signal", "add", "mon", "traces", "--apply"},
		} {
			out := p.must(t, args...)
			if args[1] == "signal" {
				out = p.syncs(t, "mon")
			}
			names(t, out, `tempo-patch\.yaml`)
			if _, now := p.filesOfMon(t); !maps.Equal(mine, now) {
				t.Errorf("autark8s %s: the folder is not as I left it", strings.Join(args, " "))
			}
			p.hasLines(t, "mon", 0, 0)
		}
	})
}

// Scenario 4: one stack at a time after the ingest moves.
func TestLGTMAcceptanceTheIngestMoves(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("flux-operator"); err != nil {
		t.Skip("flux-operator is not installed")
	}
	p := newPasswordProject(t, "mon", "prod")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "prod")
	p.retains(t, "prod", map[string]any{"logs": "90d"})
	p.bringsUpLGTM(t, "mon")
	p.hasGateway(t, "prod")
	_, mine := p.filesOfMon(t)
	monStays := func() {
		t.Helper()
		p.hasLines(t, "mon", 1, 1)
		if _, now := p.filesOfMon(t); !maps.Equal(mine, now) {
			t.Error("the folder of the old stack is not as it was")
		}
		p.inForce(t).keep(t, []string{"mon", "prod"}, map[string]kept{"prod": {"logs": "90d"}})
	}

	p.hasFolder(t, "prod", p.must(t, "observability", "set", "--cluster", "prod", "--apply"))
	p.hasLines(t, "prod", 0, 0)
	monStays()

	p.fillsIn(t, "prod")
	out := p.syncs(t, "prod")
	p.hasLines(t, "prod", 0, 0)
	names(t, out, `\blgtm\b.*`+regexp.QuoteMeta(appsOf("mon"))+`|`+regexp.QuoteMeta(appsOf("mon"))+`.*\blgtm\b`)
	monStays()
	p.passesCheck(t)

	p.takesLineOut(t, appsOf("mon"))
	p.syncs(t, "prod")
	p.isUp(t, "prod", []string{"hosts", "mon"}, []string{"mon", "prod"})
	p.syncs(t, "mon")
	if apps, _ := p.lines(t, "mon"); apps != 0 {
		t.Error("the old ingest's cluster has its stack back")
	}

	t.Run("both clusters list a stack already", func(t *testing.T) {
		p.edit(t, appsOf("mon"), func(k map[string]any) { appendTo(k, "resources", "lgtm") })
		for _, cluster := range []string{"mon", "prod"} {
			p.syncs(t, cluster)
			p.hasLines(t, "mon", 1, 1)
			p.hasLines(t, "prod", 1, 1)
		}
	})
}

// Scenario 5: a project that runs the stack sees no change.
func TestLGTMAcceptanceARunningStackIsLeftAlone(t *testing.T) {
	t.Parallel()
	project := newLGTMProject(t)
	for name, c := range map[string]struct {
		given        func(*testing.T, ingestProject)
		apps, alerts int
	}{
		"as it is": {func(*testing.T, ingestProject) {}, 1, 1},
		"through a folder of my own": {func(t *testing.T, p ingestProject) {
			p.reachesLGTMThroughMine(t)
		}, 0, 1},
		"with the starter's object store": {func(t *testing.T, p ingestProject) {
			p.puts(t, "mon", myEndpoint, startersEndpoint, myBucketPrefix, startersBucketPrefix)
		}, 1, 1},
		"without its alerts": {func(t *testing.T, p ingestProject) { p.takesLineOut(t, alertsOf("mon")) }, 1, 0},
		"without the gateway": {func(t *testing.T, p ingestProject) {
			p.edit(t, p.own("mon"), func(k map[string]any) { takesOut(k, "resources", "envoy-gateway") })
		}, 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			c.given(t, p)
			p.unchanged(t, func() {
				asks(t, "the sync", p.syncs(t, "mon"))
				said, err := p.check()
				if err != nil {
					t.Errorf("autark8s check: %s", said)
				}
				asks(t, "autark8s check", said)
			})
			p.hasLines(t, "mon", c.apps, c.alerts)
			p.runs(t, "mon", localAlloy)
		})
	}

	t.Run("in a folder of my own, without the platform's", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		if err := os.RemoveAll(p.path(derivedOfMon)); err != nil {
			t.Fatal(err)
		}
		p.edit(t, lgtmOfMon+"kustomization.yaml", func(k map[string]any) { delete(k, "components") })
		if err := os.Rename(p.path(lgtmOfMon), p.path("kubernetes/mon/apps/mine")); err != nil {
			t.Fatal(err)
		}
		p.takesLineOut(t, appsOf("mon"))
		p.edit(t, appsOf("mon"), func(k map[string]any) { appendTo(k, "resources", "mine") })
		before := projectTree(t, p.root)
		asks(t, "the sync", p.syncs(t, "mon"))
		after := projectTree(t, p.root)
		delete(after, p.path(ingestList))
		delete(after, filepath.Clean(p.path(lgtmOfMon)))
		if !maps.Equal(before, after) {
			t.Error("a sync writes more than the list of the ingest's users")
		}
		p.unchanged(t, func() { asks(t, "the next sync", p.syncs(t, "mon")) })
	})
}

// reachesLGTMThroughMine has mon list a folder of my own, which takes the stack's folder in, in place of the stack.
func (p ingestProject) reachesLGTMThroughMine(t *testing.T) {
	t.Helper()
	writeFile(t, p.path("kubernetes/mon/apps/mine/kustomization.yaml"), kustomizationHead+"resources:\n  - ../lgtm\n")
	p.takesLineOut(t, appsOf("mon"))
	p.edit(t, appsOf("mon"), func(k map[string]any) { appendTo(k, "resources", "mine") })
}

// Scenario 6: the line I take out comes back while the ingest names the cluster. That `unset` refuses while the line is there is
// scenario 5 of observability_acceptance_test.go.
func TestLGTMAcceptanceALineITakeOut(t *testing.T) {
	t.Parallel()
	p := newLGTMProject(t)
	_, mine := p.filesOfMon(t)
	apps := p.builtApps(t, "mon")
	p.takesLineOut(t, appsOf("mon"))
	folderStays := func(t *testing.T, p ingestProject) {
		t.Helper()
		if _, now := p.filesOfMon(t); !maps.Equal(mine, now) {
			t.Error("the files of the folder are not as I left them")
		}
	}
	t.Run("check", func(t *testing.T) {
		t.Parallel()
		p := p.copied(t)
		p.unchanged(t, func() {
			out, err := p.check()
			if err == nil {
				t.Error("autark8s check passes")
			}
			names(t, out, syncMon, `would change `+regexp.QuoteMeta(appsOf("mon")))
		})
	})
	t.Run("sync", func(t *testing.T) {
		t.Parallel()
		p := p.copied(t)
		p.syncs(t, "mon")
		p.hasLines(t, "mon", 1, 1)
		p.runs(t, "mon", localAlloy)
		if p.builtApps(t, "mon") != apps {
			t.Error("the apps of mon are not as before")
		}
		folderStays(t, p)
	})
	for name, args := range map[string][]string{
		"no ingest":         {"observability", "unset", "--apply"},
		"an ingest outside": {"observability", "set", "--url", ingestOutside, "--apply"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := p.copied(t)
			p.must(t, args...)
			p.syncs(t, "mon")
			p.hasLines(t, "mon", 0, 1)
			folderStays(t, p)
		})
	}
}

// Scenario 7: `component add` points to the ingest, and Radar can still be added.
func TestLGTMAcceptanceComponentAdd(t *testing.T) {
	t.Parallel()
	lgtm := []string{"cluster", "component", "add", "mon", "app:lgtm"}
	radar := []string{"cluster", "component", "add", "mon", "app:radar"}
	refused := func(t *testing.T, p ingestProject, args []string, patterns ...string) {
		t.Helper()
		p.unchanged(t, func() {
			out, err := p.says(t, noTerminal(), args...)
			if err == nil {
				t.Errorf("autark8s %s is not refused:\n%s", strings.Join(args, " "), out)
			}
			names(t, out, patterns...)
		})
	}
	added := func(t *testing.T, p ingestProject) {
		t.Helper()
		p.must(t, append(slices.Clone(radar), "--apply")...)
		if !slices.Contains(listed(t, filepath.Dir(p.path(appsOf("mon")))), "radar") {
			t.Error("Radar is not among the apps of mon")
		}
	}
	const setMon = `autark8s observability set --cluster mon`
	t.Run("no ingest", func(t *testing.T) {
		t.Parallel()
		refused(t, newPasswordProject(t, "mon"), lgtm, setMon)
	})
	t.Run("an ingest without a folder", func(t *testing.T) {
		t.Parallel()
		p := newPasswordProject(t, "mon")
		p.hasIngest(t, map[string]any{"cluster": "mon"})
		refused(t, p, lgtm, setMon)
	})
	t.Run("a stack that waits", func(t *testing.T) {
		t.Parallel()
		p := newWaitingProject(t)
		refused(t, p, lgtm, setMon)
		refused(t, p, radar, `(?i)\bradar\b`, syncMon)
	})
	t.Run("a stack that is listed", func(t *testing.T) {
		t.Parallel()
		p := newLGTMProject(t)
		refused(t, p, lgtm, setMon)
		mine := p.copied(t)
		mine.reachesLGTMThroughMine(t)
		added(t, mine)
		added(t, p)
	})
}
