// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

// The acceptance tests of scenarios 1, 2, 4, 5, 6, 7, 8 and 9 of
// design/plans/observability-from-the-project/iterations/4-passwords-scenarios.md, and the helpers of the others:
// passwords_hosts_acceptance_test.go has 3, passwords_move_acceptance_test.go has 11 and 12.
// Whoever builds the iteration does not change this file.

const (
	ingestList    = "kubernetes/mon/apps/lgtm/ingest-htpasswd.sops.yaml"
	addLGTMToMon  = `autark8s cluster component add mon app:lgtm`
	tenantRunbook = `add-an-observability-tenant`
	question      = "make these changes"

	strangersUser, strangersPassword = "stranger", "the-password-of-a-stranger-to-the-project"
	ciByHand                         = "the-password-of-ci-made-by-hand"
	hostsByHand                      = "the-password-of-the-hosts-made-by-hand"
)

// newPasswordProject is newIngestProject with real sops, where a full `cluster sync` also runs: its OpenTofu has nothing to change.
func newPasswordProject(t *testing.T, clusters ...string) ingestProject {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("findmnt is Linux's")
	}
	p := newIngestProject(t, clusters)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("ANSIBLE_INVENTORY", "")
	t.Setenv("ANSIBLE_INVENTORY_ENABLED", "")
	stubTool(t, "findmnt", "#!/bin/sh\necho tmpfs\n")
	stubTool(t, "tofu", "#!/bin/sh\nexit 0\n")
	return p
}

// hasIngest states the ingest in autark8s.yaml by hand, and brings the files of the clusters named in line.
func (p ingestProject) hasIngest(t *testing.T, ingest map[string]any, synced ...string) {
	t.Helper()
	p.edit(t, "autark8s.yaml", func(c map[string]any) { c["observability"] = map[string]any{"ingest": ingest} })
	for _, cluster := range synced {
		p.must(t, "cluster", "sync", cluster, "--files-only")
	}
}

// hasReceiver adds LGTM to mon, the project's ingest, with a list that has the users and their passwords.
func (p ingestProject) hasReceiver(t *testing.T, users map[string]string) {
	t.Helper()
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "mon")
	p.must(t, "cluster", "component", "add", "mon", "app:lgtm")
	if _, err := os.Stat(p.path(ingestList)); os.IsNotExist(err) {
		p.must(t, "secret", "new", "--k8s-secret", "lgtm/ingest-htpasswd", ingestList, ".htpasswd")
	}
	var lines strings.Builder
	for _, user := range slices.Sorted(maps.Keys(users)) {
		lines.WriteString(user + ":" + hashed(users[user]) + "\n")
	}
	p.set(t, ingestList, `["stringData"][".htpasswd"]`, lines.String())
}

// hasCredential gives the cluster a credential made by hand.
func (p ingestProject) hasCredential(t *testing.T, cluster, user, password string) {
	t.Helper()
	p.must(t, "secret", "new", "--k8s-secret", "alloy/alloy-ingest", p.credential(cluster), "username", "password")
	p.set(t, p.credential(cluster), `["stringData"]["username"]`, user)
	p.set(t, p.credential(cluster), `["stringData"]["password"]`, password)
}

// hostsHavePassword gives the hosts a password made by hand.
func (p ingestProject) hostsHavePassword(t *testing.T, password string) {
	t.Helper()
	p.must(t, "secret", "new", hostsPasswordFile, "alloy_ingest_password")
	p.set(t, hostsPasswordFile, `["alloy_ingest_password"]`, password)
}

func (p ingestProject) set(t *testing.T, file, key, value string) {
	t.Helper()
	quoted, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("sops", "set", p.path(file), key, string(quoted)).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// opened is the value at key of an encrypted file, or "" where the file is not there.
func (p ingestProject) opened(t *testing.T, file, key string) string {
	t.Helper()
	if _, err := os.Stat(p.path(file)); os.IsNotExist(err) {
		return ""
	}
	out, err := exec.Command("sops", "decrypt", "--extract", key, p.path(file)).Output()
	if err != nil {
		t.Fatalf("open %s: %v", file, err)
	}
	return strings.TrimSuffix(string(out), "\n")
}

func (p ingestProject) userOf(t *testing.T, cluster string) string {
	t.Helper()
	return p.opened(t, p.credential(cluster), `["stringData"]["username"]`)
}

func (p ingestProject) passwordOf(t *testing.T, cluster string) string {
	t.Helper()
	return p.opened(t, p.credential(cluster), `["stringData"]["password"]`)
}

func (p ingestProject) hostsPassword(t *testing.T) string {
	t.Helper()
	return p.opened(t, hostsPasswordFile, `["alloy_ingest_password"]`)
}

// hashed is the password as the ingest's gateway reads it.
func hashed(password string) string {
	sum := sha1.Sum([]byte(password))
	return "{SHA}" + base64.StdEncoding.EncodeToString(sum[:])
}

// accepts holds that the ingest's list has these users with these passwords, and no other line.
func (p ingestProject) accepts(t *testing.T, users map[string]string) {
	t.Helper()
	got := map[string]string{}
	for _, line := range strings.Split(p.opened(t, ingestList, `["stringData"][".htpasswd"]`), "\n") {
		if line == "" {
			continue
		}
		user, hash, _ := strings.Cut(line, ":")
		if _, twice := got[user]; twice {
			t.Errorf("the ingest's list has the user %s twice", user)
		}
		got[user] = hash
	}
	want := map[string]string{}
	for user, password := range users {
		want[user] = hashed(password)
	}
	if !maps.Equal(got, want) {
		t.Errorf("the ingest's list has %v, want %v", got, want)
	}
}

// isMade holds that a password was made, long, and that the output shows neither it nor its hash.
func isMade(t *testing.T, whose, password, out string) {
	t.Helper()
	if len(password) < 32 {
		t.Fatalf("no long password for %s, but %q, after:\n%s", whose, password, out)
	}
	if strings.Contains(out, password) || strings.Contains(out, strings.TrimPrefix(hashed(password), "{SHA}")) {
		t.Errorf("shows the password of %s, or its hash:\n%s", whose, out)
	}
}

// wouldWrite holds that the output names each file as one the command would make or change.
func wouldWrite(t *testing.T, out string, files ...string) {
	t.Helper()
	for _, file := range files {
		names(t, out, `(?m)^\s*would (create|change) `+regexp.QuoteMeta(file)+`\b`)
	}
}

// secretsOf are the project's encrypted files, by path.
func (p ingestProject) secretsOf(t *testing.T) map[string]string {
	t.Helper()
	files := projectTree(t, p.root)
	maps.DeleteFunc(files, func(path, _ string) bool { return !strings.HasSuffix(path, ".sops.yaml") })
	return files
}

// keepsSecrets runs do, and fails when an encrypted file is not as before.
func (p ingestProject) keepsSecrets(t *testing.T, do func()) {
	t.Helper()
	before := p.secretsOf(t)
	do()
	after := p.secretsOf(t)
	for path := range before {
		if before[path] != after[path] {
			t.Errorf("changed or removed %s", path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("made %s", path)
		}
	}
}

func saysYes() io.Reader { return interact.AsTerminal(strings.NewReader("y\n")) }
func saysNo() io.Reader  { return interact.AsTerminal(strings.NewReader("n\n")) }

// agree runs the command in a terminal with a yes, and returns what it said, and what of that came before the question.
func (p ingestProject) agree(t *testing.T, asks string, args ...string) (all, before string) {
	t.Helper()
	all, err := p.says(t, saysYes(), args...)
	if err != nil {
		t.Fatalf("autark8s %s: %s", strings.Join(args, " "), all)
	}
	before, _, asked := strings.Cut(all, asks)
	if !asked {
		t.Fatalf("autark8s %s did not ask %q:\n%s", strings.Join(args, " "), asks, all)
	}
	return all, before
}

// Scenario 1: a new cluster gets its password, and the ingest accepts it. A tenant without an Alertmanager config is pointed at
// the runbook.
func TestPasswordsAcceptanceANewClusterIsAccepted(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	for state, given := range map[string]func(ingestProject){
		"no credential file": func(ingestProject) {},
		"a credential file with empty values": func(p ingestProject) {
			p.must(t, "secret", "new", "--k8s-secret", "alloy/alloy-ingest", p.credential("ci"), "username", "password")
		},
	} {
		for config, hasConfig := range map[string]bool{"an Alertmanager config": true, "no Alertmanager config": false} {
			t.Run(state+", "+config, func(t *testing.T) {
				p := project.copied(t)
				given(p)
				if !hasConfig {
					if err := os.Remove(p.path("kubernetes/mon/apps/lgtm/alertmanager/ci.yaml")); err != nil {
						t.Fatal(err)
					}
				}
				if out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--check"); err == nil || !strings.Contains(out, p.credential("ci")) {
					t.Errorf("--check does not fail on a writer without a password and name its file: %v\n%s", err, out)
				}

				out, before := p.agree(t, question, "cluster", "sync", "ci")
				wouldWrite(t, before, p.credential("ci"), ingestList)
				password := p.passwordOf(t, "ci")
				isMade(t, "ci", password, out)
				if user := p.userOf(t, "ci"); user != "ci" {
					t.Errorf("the credential of ci has the user %q", user)
				}
				p.runs(t, "ci", remoteAlloy)
				p.accepts(t, map[string]string{strangersUser: strangersPassword, "ci": password})
				if named := strings.Contains(out, tenantRunbook); named == hasConfig {
					t.Errorf("names the tenant runbook: %v, with an Alertmanager config for ci: %v\n%s", named, hasConfig, out)
				}

				p.must(t, "cluster", "sync", "ci", "--check")
				p.unchanged(t, func() { p.must(t, "cluster", "sync", "ci", "--apply") })
			})
		}
	}
}

// Scenario 2: a writer set up before there is a receiver is accepted once there is one, with the password it has.
func TestPasswordsAcceptanceAWriterBeforeTheReceiver(t *testing.T) {
	for name, c := range map[string]struct {
		clusters []string
		setUp    func(t *testing.T, p ingestProject)
	}{
		"mon has no LGTM, a sync and a host command": {[]string{"mon", "ci"}, func(t *testing.T, p ingestProject) {
			p.hasIngest(t, map[string]any{"cluster": "mon"}, "mon")
			stubPlaybook(t)
			for _, args := range [][]string{{"cluster", "sync", "ci", "--apply"}, {"host", "configure", "host-1", "--apply"}} {
				names(t, p.must(t, args...), addLGTMToMon)
			}
		}},
		"mon does not exist, `observability set`": {[]string{"ci"}, func(t *testing.T, p ingestProject) {
			names(t, p.must(t, "observability", "set", "--cluster", "mon", "--apply"), addLGTMToMon)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPasswordProject(t, c.clusters...)
			c.setUp(t, p)
			ci, hosts := p.passwordOf(t, "ci"), p.hostsPassword(t)
			isMade(t, "ci", ci, "")
			isMade(t, "the hosts", hosts, "")
			if ci == hosts {
				t.Error("ci and the hosts have one password")
			}
			p.runs(t, "ci", remoteAlloy)

			if !slices.Contains(c.clusters, "mon") {
				p.must(t, ingestClusterArgs("mon")...)
			}
			out := p.must(t, "cluster", "component", "add", "mon", "app:lgtm")
			p.accepts(t, map[string]string{"ci": ci, "hosts": hosts})
			if p.passwordOf(t, "ci") != ci || p.hostsPassword(t) != hosts {
				t.Error("a password is another than before LGTM was added")
			}
			names(t, out, `(?m)^created `+regexp.QuoteMeta(ingestList)+`$`)
			if regexp.MustCompile(`(?m)^\s*add\s+` + regexp.QuoteMeta(ingestList)).MatchString(out) {
				t.Errorf("asks for the file it made:\n%s", out)
			}
		})
	}
}

// Scenario 4: a project that has its passwords keeps them, and so does its ingest's list.
func TestPasswordsAcceptanceAProjectKeepsItsPasswords(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasCredential(t, "ci", "ci", ciByHand)
	p.hostsHavePassword(t, hostsByHand)
	users := map[string]string{strangersUser: strangersPassword, "ci": ciByHand, "hosts": hostsByHand}
	p.hasReceiver(t, users)
	stubPlaybook(t)
	p.keepsSecrets(t, func() {
		for _, args := range [][]string{
			{"cluster", "sync", "ci", "--apply"},
			{"cluster", "sync", "mon", "--apply"},
			{"host", "configure", "host-1", "--apply"},
			{"observability", "set", "--cluster", "mon", "--apply"},
		} {
			p.must(t, args...)
		}
	})
	p.accepts(t, users)
	p.runs(t, "ci", remoteAlloy)
}

// Scenario 5: a run that only shows changes names the files, and writes none.
func TestPasswordsAcceptanceAShowingRunWritesNoSecret(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	stubPlaybook(t)
	for _, c := range []struct {
		args, files []string
	}{
		{[]string{"cluster", "sync", "ci"}, []string{p.credential("ci"), ingestList}},
		{[]string{"observability", "set", "--cluster", "mon"}, []string{p.credential("ci"), hostsPasswordFile, ingestList}},
		{[]string{"host", "configure", "host-1"}, []string{hostsPasswordFile, ingestList}},
	} {
		for how, in := range map[string]func() io.Reader{"a no": saysNo, "no terminal and no --apply": noTerminal} {
			t.Run(strings.Join(c.args, " ")+", "+how, func(t *testing.T) {
				p.unchanged(t, func() {
					out, err := p.says(t, in(), c.args...)
					if err != nil {
						t.Fatal(out)
					}
					wouldWrite(t, out, c.files...)
				})
			})
		}
	}
}

// Scenario 6: a credential with a user of its own stays in a person's hands, with its line, also when the user is the hosts'.
func TestPasswordsAcceptanceAUserOfItsOwnIsLeftAlone(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	for user, users := range map[string]map[string]string{
		"ci-old": {strangersUser: strangersPassword, "ci-old": "the-password-the-ingest-has-for-ci-old"},
		"hosts":  {strangersUser: strangersPassword, "hosts": hostsByHand},
	} {
		t.Run(user, func(t *testing.T) {
			p := project.copied(t)
			p.hostsHavePassword(t, hostsByHand)
			p.hasCredential(t, "ci", user, ciByHand)
			users := maps.Clone(users)
			users["hosts"] = hostsByHand
			p.hasReceiver(t, users)
			for _, cluster := range []string{"ci", "mon"} {
				p.keepsSecrets(t, func() {
					names(t, p.must(t, "cluster", "sync", cluster, "--apply"), `\bci\b.*\b`+user+`\b.*\bby hand\b|\b`+user+`\b.*\bci\b.*\bby hand\b`)
				})
			}
			p.accepts(t, users)
			p.runs(t, "ci", remoteAlloy)
		})
	}
}

// Scenario 7: the ingest follows the writer, from a sync of the writer or of the ingest's cluster.
func TestPasswordsAcceptanceTheIngestFollowsTheWriter(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasCredential(t, "ci", "ci", ciByHand)
	project.hostsHavePassword(t, hostsByHand)
	for line, given := range map[string]map[string]string{
		"another password": {strangersUser: strangersPassword, "ci": "an-older-password-of-ci", "hosts": "an-older-password-of-the-hosts"},
		"no line":          {strangersUser: strangersPassword},
	} {
		for _, synced := range []string{"ci", "mon"} {
			t.Run(line+", sync "+synced, func(t *testing.T) {
				p := project.copied(t)
				p.hasReceiver(t, given)
				want := maps.Clone(given)
				want["ci"] = ciByHand
				if synced == "mon" {
					want["hosts"] = hostsByHand
				}
				credential := p.secretsOf(t)[p.path(p.credential("ci"))]
				_, before := p.agree(t, question, "cluster", "sync", synced)
				wouldWrite(t, before, ingestList)
				p.accepts(t, want)
				if p.secretsOf(t)[p.path(p.credential("ci"))] != credential {
					t.Error("the credential of ci is not as it was")
				}
			})
		}
	}
}

// Scenario 8, but for what the tests of a host's Alloy hold: an ingest outside the project gets no made-up password.
func TestPasswordsAcceptanceAnIngestOutsideGetsNone(t *testing.T) {
	p := newPasswordProject(t, "ci")
	p.hasIngest(t, map[string]any{"url": ingestOutside}, "ci")
	p.keepsSecrets(t, func() {
		names(t, p.must(t, "cluster", "sync", "ci", "--apply"), regexp.QuoteMeta(p.credential("ci")))
		names(t, p.must(t, "observability", "set", "--url", ingestOutside, "--apply"), regexp.QuoteMeta(p.credential("ci")), regexp.QuoteMeta(hostsPasswordFile))
	})
	names(t, p.must(t, "host", "add", "host-2", "--address", "198.51.100.12", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"), regexp.QuoteMeta(hostsPasswordFile))
	if p.hostsPassword(t) != "" {
		t.Error("the hosts have a password")
	}
	p.runs(t, "ci", noAlloy)
}

// Scenario 9: without an admin's key the writer gets its password, and the ingest learns it from an admin's sync.
func TestPasswordsAcceptanceWithoutAnAdminsKey(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	users := map[string]string{strangersUser: strangersPassword}
	project.hasReceiver(t, users)
	admins := os.Getenv("SOPS_AGE_KEY")
	stranger, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("no credential file", func(t *testing.T) {
		p := project.copied(t)
		list := p.secretsOf(t)[p.path(ingestList)]
		t.Setenv("SOPS_AGE_KEY", stranger.String())
		names(t, p.must(t, "cluster", "sync", "ci", "--files-only"), "autark8s cluster sync mon")
		if p.secretsOf(t)[p.path(ingestList)] != list {
			t.Error("the ingest's list is not as it was")
		}
		p.unchanged(t, func() { p.must(t, "cluster", "sync", "ci", "--files-only") })

		t.Setenv("SOPS_AGE_KEY", admins)
		password := p.passwordOf(t, "ci")
		isMade(t, "ci", password, "")
		p.accepts(t, users)
		p.must(t, "cluster", "sync", "mon", "--apply")
		if p.passwordOf(t, "ci") != password {
			t.Error("the password of ci is another than before the admin's sync")
		}
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "ci": password})
	})

	t.Run("a credential file with empty values", func(t *testing.T) {
		p := project.copied(t)
		p.must(t, "secret", "new", "--k8s-secret", "alloy/alloy-ingest", p.credential("ci"), "username", "password")
		t.Setenv("SOPS_AGE_KEY", stranger.String())
		p.unchanged(t, func() {
			out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only")
			if err == nil {
				t.Error("does not stop")
			}
			names(t, out, filepath.Base(credentialFile))
		})
	})
}
