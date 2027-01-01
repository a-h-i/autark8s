// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"
)

// keyless takes the admin's key away until the test ends, or until the returned function gives it back.
func keyless(t *testing.T) (admin func()) {
	t.Helper()
	key := os.Getenv("SOPS_AGE_KEY")
	stranger, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY", stranger.String())
	return func() { t.Setenv("SOPS_AGE_KEY", key) }
}

func TestNoClusterTakesTheHostsName(t *testing.T) {
	p := newIngestProject(t, nil)
	p.unchanged(t, func() {
		out, err := p.says(t, noTerminal(), ingestClusterArgs("hosts")...)
		if err == nil || !strings.Contains(err.Error(), "the user all hosts send their telemetry with") {
			t.Errorf("%v\n%s", err, out)
		}
	})
}

func TestAStackReadyButForItsListWaitsForAnAdminsKey(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasCredential(t, "ci", "ci", ciByHand)
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "mon", "ci")
	p.hasGateway(t, "mon")
	p.syncs(t, "mon")
	p.fillsIn(t, "mon")
	admin := keyless(t)
	asks(t, "a sync without a key", p.syncs(t, "mon"), theList)
	p.hasLines(t, "mon", 0, 0)
	if _, err := os.Stat(p.path(ingestList)); err == nil {
		t.Error("made a list that lacks ci")
	}
	p.unchanged(t, func() {
		if out := p.must(t, "cluster", "sync", "ci", "--files-only"); strings.Contains(out, "alloy:") {
			t.Errorf("a sync without a key, with no password to make, is not quiet:\n%s", out)
		}
	})
	admin()
	p.must(t, "cluster", "sync", "mon", "--files-only")
	p.accepts(t, map[string]string{"ci": ciByHand})
}

func TestAListThatIsThereGetsItsWritersWhileTheStackWaits(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasCredential(t, "ci", "ci", ciByHand)
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "mon", "ci")
	p.makes(t, ingestList, "lgtm/ingest-htpasswd", ".htpasswd")
	p.set(t, ingestList, `["stringData"][".htpasswd"]`, "me:"+hashed("mine")+"\n")
	p.syncs(t, "mon")
	p.hasLines(t, "mon", 0, 0)
	p.accepts(t, map[string]string{"me": "mine", "ci": ciByHand})
}

func TestAStackBeforeAnyWriterGetsItsListWithTheFirst(t *testing.T) {
	p := newPasswordProject(t, "mon")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "mon")
	p.hasGateway(t, "mon")
	p.syncs(t, "mon")
	p.fillsIn(t, "mon")
	asks(t, "a sync before any writer", p.syncs(t, "mon"), theList)
	p.must(t, ingestClusterArgs("ci")...)
	names(t, p.syncs(t, "mon"), `(?m)^created `+regexp.QuoteMeta(ingestList)+`$`)
	p.hasLines(t, "mon", 1, 1)
	p.accepts(t, map[string]string{"ci": p.passwordOf(t, "ci")})
	for _, made := range []string{ingestList, p.credential("ci")} {
		if got := readYAML(t, p.path(made))["type"]; got != "Opaque" {
			t.Errorf("%s has the type %v, want Opaque, as `autark8s secret new` writes it", made, got)
		}
	}
}

func TestAClusterAlreadyNamedHostsKeepsItsLineByHand(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.renamed(t, "ci", "hosts")
	p.hostsHavePassword(t, hostsByHand)
	users := map[string]string{"hosts": ciByHand}
	for state, given := range map[string]func(p ingestProject){
		"without a credential": func(ingestProject) {},
		"with one":             func(p ingestProject) { p.hasCredential(t, "hosts", "hosts", ciByHand) },
	} {
		t.Run(state, func(t *testing.T) {
			p := p.copied(t)
			given(p)
			p.hasReceiver(t, users)
			p.keepsSecrets(t, func() {
				for _, cluster := range []string{"hosts", "mon"} {
					names(t, p.must(t, "cluster", "sync", cluster, "--files-only"), `the cluster hosts .*\bby hand\b`)
				}
			})
			p.accepts(t, users)
		})
	}

	t.Run("and the hosts get their password without a line", func(t *testing.T) {
		p := p.copied(t)
		if err := os.Remove(p.path(hostsPasswordFile)); err != nil {
			t.Fatal(err)
		}
		p.hasReceiver(t, users)
		stubPlaybook(t)
		names(t, p.must(t, "host", "configure", "host-1", "--apply"), `the cluster hosts .*\bby hand\b`)
		isMade(t, "the hosts", p.hostsPassword(t), "")
		p.accepts(t, users)
	})
}

// renamed gives a cluster another name in the files a sync reads, as a project from before the name was refused has it.
func (p ingestProject) renamed(t *testing.T, from, to string) {
	t.Helper()
	for old, now := range map[string]string{topology(from): topology(to), "kubernetes/" + from: "kubernetes/" + to} {
		if err := os.Rename(p.path(old), p.path(now)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(p.path("kubernetes/"+to+"/"+from+".autark8s.yaml"), p.path("kubernetes/"+to+"/"+to+".autark8s.yaml")); err != nil {
		t.Fatal(err)
	}
	p.edit(t, topology(to), func(c map[string]any) { c["name"], c["api_hostname"] = to, "k8s."+to+"."+ingestZone })
	p.edit(t, "autark8s.yaml", func(c map[string]any) {
		clusters := c["clusters"].(map[string]any)
		clusters[to] = clusters[from]
		delete(clusters, from)
	})
	if err := os.RemoveAll(p.path("talos/" + from)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(p.path("tofu/clusters/" + from)); err != nil {
		t.Fatal(err)
	}
	p.must(t, "secret", "sync")
}

func TestASetThatBrokeOffIsFinishedByTheNext(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	set := []string{"observability", "set", "--cluster", "mon", "--apply"}

	t.Run("at the ingest's list", func(t *testing.T) {
		p := project.copied(t)
		restore := sopsThat(t, `case " $* " in *" set "*ingest-htpasswd*) echo broke off >&2; exit 1 ;; esac`)
		p.keepsSecrets(t, func() {
			if out, err := p.says(t, noTerminal(), set...); err == nil || !strings.Contains(err.Error(), "broke off") {
				t.Fatalf("%v\n%s", err, out)
			}
		})
		restore()
		p.must(t, set...)
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "ci": p.passwordOf(t, "ci"), "hosts": p.hostsPassword(t)})
		p.runs(t, "ci", remoteAlloy)
	})
	configure, sync := []string{"host", "configure", "host-1", "--apply"}, []string{"cluster", "sync", "ci", "--files-only"}
	for name, c := range map[string]struct {
		// file is the writer's, and broken the one that can't be put in place.
		file, broken string
		args         []string
	}{
		"at the list, before the hosts' password":  {hostsPasswordFile, ingestList, configure},
		"at the hosts' password, after the list":   {hostsPasswordFile, hostsPasswordFile, configure},
		"at the list, before a cluster's password": {project.credential("ci"), ingestList, sync},
		"at a cluster's password, after the list":  {project.credential("ci"), project.credential("ci"), sync},
	} {
		t.Run(name, func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root writes into a folder that takes no writes")
			}
			p := project.copied(t)
			stubPlaybook(t)
			folder := filepath.Dir(p.path(c.broken))
			restore := sopsThat(t, `case " $* " in *" set "*ingest-htpasswd*) chmod 555 '`+folder+`' ;; esac`)
			out, err := p.says(t, noTerminal(), c.args...)
			if err := os.Chmod(folder, 0o755); err != nil {
				t.Fatal(err)
			}
			if err == nil {
				t.Fatalf("no error:\n%s", out)
			}
			if _, err := os.Stat(p.path(c.file)); err == nil {
				t.Fatalf("%s is there, so no later run brings its password into the list", c.file)
			}
			restore()
			p.must(t, c.args...)
			want := map[string]string{strangersUser: strangersPassword}
			if c.file == hostsPasswordFile {
				want["hosts"] = p.hostsPassword(t)
			} else {
				want["ci"] = p.passwordOf(t, "ci")
			}
			p.accepts(t, want)
		})
	}

	t.Run("before the settings have the new address", func(t *testing.T) {
		p := project.copied(t)
		p.hasCredential(t, "ci", "ci", ciByHand)
		p.must(t, "observability", "set", "--url", ingestOutside, "--apply")
		p.hasIngest(t, map[string]any{"url": movedTo})
		out := p.must(t, "observability", "set", "--url", movedTo, "--apply")
		if got := credentialsNamed(out, []string{p.credential("ci")}); len(got) != 1 {
			t.Errorf("does not name the credential of ci:\n%s", out)
		}
	})
}

func TestTheCommandsThatWriteAClustersFilesMakeItsPassword(t *testing.T) {
	project := newPasswordProject(t, "mon")
	users := map[string]string{strangersUser: strangersPassword}
	project.hasReceiver(t, users)

	t.Run("cluster add", func(t *testing.T) {
		p := project.copied(t)
		out := p.must(t, ingestClusterArgs("ci")...)
		password := p.passwordOf(t, "ci")
		isMade(t, "ci", password, out)
		names(t, out, `(?m)^created `+regexp.QuoteMeta(p.credential("ci"))+`$`, `(?m)^changed `+regexp.QuoteMeta(ingestList)+`$`)
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "ci": password})
		p.runs(t, "ci", remoteAlloy)
	})

	t.Run("cluster add, without a key", func(t *testing.T) {
		p := project.copied(t)
		admin := keyless(t)
		names(t, p.must(t, ingestClusterArgs("ci")...), "autark8s cluster sync mon")
		admin()
		isMade(t, "ci", p.passwordOf(t, "ci"), "")
		p.accepts(t, users)
	})

	t.Run("cluster signal add", func(t *testing.T) {
		p := project.copied(t)
		p.must(t, ingestClusterArgs("ci")...)
		p.sendsNothing(t, "ci")
		if err := os.Remove(p.path(p.credential("ci"))); err != nil {
			t.Fatal(err)
		}
		p.must(t, "cluster", "sync", "ci", "--files-only")
		p.runs(t, "ci", noAlloy)
		p.unchanged(t, func() {
			wouldWrite(t, p.must(t, "cluster", "signal", "add", "ci", "logs"), p.credential("ci"), ingestList)
		})
		out := p.must(t, "cluster", "signal", "add", "ci", "logs", "--apply")
		password := p.passwordOf(t, "ci")
		isMade(t, "ci", password, out)
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "ci": password})
		p.runs(t, "ci", remoteSending("logs"))
	})
}

func TestTheHostsPasswordJoinsTheSecretsTheyHave(t *testing.T) {
	p := newPasswordProject(t, "mon")
	p.hasReceiver(t, nil)
	stubPlaybook(t)
	p.must(t, "secret", "new", hostsPasswordFile, "of_their_own", "alloy_ingest_password")
	p.set(t, hostsPasswordFile, `["of_their_own"]`, "kept")

	admin := keyless(t)
	p.unchanged(t, func() {
		out, err := p.says(t, noTerminal(), "host", "configure", "host-1", "--apply")
		if err == nil || !strings.Contains(out, hostsPasswordFile) {
			t.Errorf("without a key: %v\n%s", err, out)
		}
	})
	admin()
	p.must(t, "host", "configure", "host-1", "--apply")
	p.accepts(t, map[string]string{"hosts": p.hostsPassword(t)})
	if got := p.opened(t, hostsPasswordFile, `["of_their_own"]`); got != "kept" {
		t.Errorf("another secret of the hosts is %q", got)
	}
}

// A list without every writer would lock the others out, so it is made whole or not at all.
func TestAMissingListIsMadeWholeOrNotAtAll(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, nil)
	project.hasCredential(t, "ci", "ci", ciByHand)
	project.hostsHavePassword(t, hostsByHand)
	if err := os.Remove(project.path(ingestList)); err != nil {
		t.Fatal(err)
	}

	t.Run("by a sync of one cluster", func(t *testing.T) {
		p := project.copied(t)
		p.must(t, "cluster", "sync", "ci", "--files-only")
		p.accepts(t, map[string]string{"ci": ciByHand, "hosts": hostsByHand})
	})
	t.Run("without a key", func(t *testing.T) {
		p := project.copied(t)
		keyless(t)
		names(t, p.must(t, ingestClusterArgs("prod")...), "autark8s cluster sync mon")
		if _, err := os.Stat(p.path(ingestList)); err == nil {
			t.Error("made a list that lacks ci and the hosts")
		}
	})
}

// meanwhile stands in for Ansible, whose dry run lasts while another run puts a file in place.
func meanwhile(t *testing.T, from, to string) {
	t.Helper()
	stubTool(t, "ansible-playbook", "#!/bin/sh\ncase \" $* \" in *\" --check \"*) mkdir -p '"+filepath.Dir(to)+"' && cp '"+from+"' '"+to+"' ;; esac\n")
}

func TestWhatAnotherRunWroteMeanwhileIsKept(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})

	t.Run("the hosts' password", func(t *testing.T) {
		p, other := project.copied(t), project.copied(t)
		other.hostsHavePassword(t, hostsByHand)
		meanwhile(t, other.path(hostsPasswordFile), p.path(hostsPasswordFile))
		if out, err := p.says(t, yes(), "host", "configure", "host-1"); err == nil || !strings.Contains(err.Error(), "run this again") {
			t.Errorf("%v\n%s", err, out)
		}
		if p.hostsPassword(t) != hostsByHand {
			t.Error("the other run's password is gone")
		}
		p.accepts(t, map[string]string{strangersUser: strangersPassword})
	})
	t.Run("a line of the list", func(t *testing.T) {
		p, other := project.copied(t), project.copied(t)
		other.hasReceiver(t, map[string]string{strangersUser: strangersPassword, "added": hostsByHand})
		meanwhile(t, other.path(ingestList), p.path(ingestList))
		if out, err := p.says(t, yes(), "host", "configure", "host-1"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "added": hostsByHand, "hosts": p.hostsPassword(t)})
	})
}

// sopsThat runs a line of shell before the real sops, until restore.
func sopsThat(t *testing.T, line string) (restore func()) {
	t.Helper()
	sops, err := exec.LookPath("sops")
	if err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	stubTool(t, "sops", "#!/bin/sh\n"+line+"\nexec "+sops+" \"$@\"\n")
	return func() { t.Setenv("PATH", path) }
}

func TestTwoRunsAtOnceLoseNoPassword(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci", "prod")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	stubPlaybook(t)
	sopsThat(t, `case " $* " in *" set "*) sleep 0.2 ;; esac`)
	atOnce := func(p ingestProject, commands ...[]string) (errs []error) {
		done := make(chan error)
		for _, args := range commands {
			go func() {
				_, err := runIn(t, noTerminal(), append([]string{"--project", p.root}, args...)...)
				done <- err
			}()
		}
		for range commands {
			if err := <-done; err != nil {
				errs = append(errs, err)
			}
		}
		return errs
	}

	t.Run("of two clusters", func(t *testing.T) {
		p := project.copied(t)
		if errs := atOnce(p, []string{"cluster", "sync", "ci", "--files-only"}, []string{"cluster", "sync", "prod", "--files-only"}); len(errs) > 0 {
			t.Error(errs)
		}
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "ci": p.passwordOf(t, "ci"), "prod": p.passwordOf(t, "prod")})
	})
	t.Run("of the hosts", func(t *testing.T) {
		p := project.copied(t)
		configure := []string{"host", "configure", "host-1", "--apply"}
		for _, err := range atOnce(p, configure, configure) {
			if !strings.Contains(err.Error(), "run this again") {
				t.Error(err)
			}
		}
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "hosts": p.hostsPassword(t)})
	})
}

func TestALineAddedWhileTheListIsWrittenIsKept(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	project.hasCredential(t, "ci", "ci", ciByHand)
	p, other := project.copied(t), project.copied(t)
	added := map[string]string{strangersUser: strangersPassword, "added": hostsByHand}
	other.hasReceiver(t, added)
	sopsThat(t, `case " $* " in *" set "*) cp '`+other.path(ingestList)+`' '`+p.path(ingestList)+`' ;; esac`)
	if out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only"); err == nil || !strings.Contains(err.Error(), "run this again") {
		t.Errorf("%v\n%s", err, out)
	}
	p.accepts(t, added)
}

func TestAnEditWhileAFileIsDecryptedIsKept(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	project.encrypted(t, project.credential("ci"), "alloy", "alloy-ingest", "stringData", map[string]string{"username": "", "password": ""})
	sops, err := exec.LookPath("sops")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{ingestList, project.credential("ci")} {
		t.Run(file, func(t *testing.T) {
			p, other := project.copied(t), project.copied(t)
			other.hasReceiver(t, map[string]string{strangersUser: strangersPassword, "added": hostsByHand})
			other.encrypted(t, p.credential("ci"), "alloy", "alloy-ingest", "stringData", map[string]string{"username": "ci", "password": ciByHand})
			reads := filepath.Join(t.TempDir(), "reads")
			// The plan reads the file first, and the write second.
			restore := sopsThat(t, `case " $* " in *" decrypt "*'`+file+`'*) echo >>'`+reads+`'
if [ "$(wc -l <'`+reads+`')" -eq 2 ]; then '`+sops+`' "$@"; e=$?; cp '`+other.path(file)+`' '`+p.path(file)+`'; exit $e; fi ;; esac`)
			defer restore()
			out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only")
			if err == nil || !strings.Contains(err.Error(), file+" changed while this ran") {
				t.Errorf("%v\n%s", err, out)
			}
			now, err := os.ReadFile(p.path(file))
			if err != nil {
				t.Fatal(err)
			}
			if edited, err := os.ReadFile(other.path(file)); err != nil || string(now) != string(edited) {
				t.Errorf("the edit of %s is gone (%v)", file, err)
			}
		})
	}
}

func TestAUserHasOneLineInTheList(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasReceiver(t, map[string]string{strangersUser: strangersPassword, "ci": "an-older-password-of-ci"})
	p.hasCredential(t, "ci", "ci", ciByHand)
	list := p.opened(t, ingestList, `["stringData"][".htpasswd"]`)
	p.set(t, ingestList, `["stringData"][".htpasswd"]`, strings.TrimRight(list, "\n")+"\n"+list)
	p.must(t, "cluster", "sync", "ci", "--files-only")
	got := p.opened(t, ingestList, `["stringData"][".htpasswd"]`)
	if n := strings.Count("\n"+got, "\nci:"); n != 1 {
		t.Errorf("the list has %d lines for ci", n)
	}
}

func TestTheHostsPasswordHasNoNewlineAtItsEnd(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasReceiver(t, map[string]string{"hosts": hostsByHand})
	p.hasCredential(t, "ci", "ci-old", ciByHand)
	p.hostsHavePassword(t, hostsByHand+"\n")
	p.keepsSecrets(t, func() { p.must(t, "cluster", "sync", "mon", "--files-only") })
}

func TestAStackIsListedWithItsListOrNotAtAll(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasIngest(t, map[string]any{"cluster": "mon"})
	project.hasGateway(t, "mon")
	project.syncs(t, "mon")
	project.fillsIn(t, "mon")
	add := []string{"cluster", "sync", "mon", "--files-only"}

	t.Run("a broken credential stops it before it writes", func(t *testing.T) {
		p := project.copied(t)
		p.encrypted(t, p.credential("ci"), "alloy", "alloy-ingest", "data", map[string]string{"username": "Y2k=", "password": "not-base64-plain"})
		p.unchanged(t, func() {
			if out, err := p.says(t, noTerminal(), add...); err == nil || !strings.Contains(err.Error(), "not base64") {
				t.Errorf("%v\n%s", err, out)
			}
		})
	})
	t.Run("a list that can't be written", func(t *testing.T) {
		p := project.copied(t)
		p.hasCredential(t, "ci", "ci", ciByHand)
		sopsThat(t, `case " $* " in *" encrypt "*) echo broke off >&2; exit 1 ;; esac`)
		out, err := p.says(t, noTerminal(), add...)
		if err == nil || !strings.Contains(err.Error(), ingestList) {
			t.Errorf("%v\n%s", err, out)
		}
		p.hasLines(t, "mon", 0, 0)
	})
}

func TestASecretThatIsNotBase64StopsTheCommand(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	for file, broken := range map[string]func(ingestProject){
		project.credential("ci"): func(p ingestProject) {
			p.encrypted(t, p.credential("ci"), "alloy", "alloy-ingest", "data", map[string]string{"username": "Y2k=", "password": "not-base64-plain"})
		},
		ingestList: func(p ingestProject) {
			p.hasCredential(t, "ci", "ci", ciByHand)
			p.encrypted(t, ingestList, "lgtm", "ingest-htpasswd", "data", map[string]string{".htpasswd": "c3Ry YW5n"})
		},
	} {
		t.Run(file, func(t *testing.T) {
			p := project.copied(t)
			broken(p)
			p.unchanged(t, func() {
				out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only")
				if err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "is not base64") {
					t.Errorf("%v\n%s", err, out)
				}
			})
		})
	}
}

func TestACredentialWithoutAPassword(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, nil)

	t.Run("and with another user stops the command", func(t *testing.T) {
		p := project.copied(t)
		p.hasCredential(t, "ci", "ci-old", "")
		p.unchanged(t, func() {
			out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only")
			if err == nil || !strings.Contains(err.Error(), "ci-old") {
				t.Errorf("%v\n%s", err, out)
			}
		})
	})
	t.Run("is filled in where its keys are", func(t *testing.T) {
		p := project.copied(t)
		p.encrypted(t, p.credential("ci"), "alloy", "alloy-ingest", "data", map[string]string{"username": "", "password": ""})
		p.must(t, "cluster", "sync", "ci", "--files-only")
		raw, err := os.ReadFile(p.path(p.credential("ci")))
		if err != nil || strings.Contains(string(raw), "stringData:") {
			t.Errorf("the values are not under data: %v", err)
		}
		user, err := base64.StdEncoding.DecodeString(p.opened(t, p.credential("ci"), `["data"]["username"]`))
		if err != nil || string(user) != "ci" {
			t.Errorf("the user is %q (%v)", user, err)
		}
	})
}

// encryptsOnlyData makes every rule of the project's .sops.yaml encrypt what is under data alone.
func (p ingestProject) encryptsOnlyData(t *testing.T) {
	t.Helper()
	p.edit(t, ".sops.yaml", func(c map[string]any) {
		for _, rule := range c["creation_rules"].([]any) {
			delete(rule.(map[string]any), "unencrypted_suffix")
			rule.(map[string]any)["encrypted_regex"] = "^data$"
		}
	})
}

func TestAPasswordIsNeverWrittenInClear(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, nil)
	stubPlaybook(t)
	sync := []string{"cluster", "sync", "ci", "--files-only"}
	for name, c := range map[string]struct {
		given func(ingestProject)
		file  string
		args  []string
	}{
		"in a new credential": {func(p ingestProject) { p.encryptsOnlyData(t) }, project.credential("ci"), sync},
		"in a credential with a rule of its own": {func(p ingestProject) {
			rules := p.path(".sops.yaml")
			kept, err := os.ReadFile(rules)
			if err != nil {
				t.Fatal(err)
			}
			p.encryptsOnlyData(t)
			p.encrypted(t, p.credential("ci"), "alloy", "alloy-ingest", "data", map[string]string{"username": ""})
			writeFile(t, rules, string(kept))
		}, project.credential("ci"), sync},
		"in the hosts' secrets": {func(p ingestProject) { p.encryptsOnlyData(t) }, hostsPasswordFile, []string{"host", "configure", "host-1", "--apply"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			c.given(p)
			p.keepsSecrets(t, func() {
				out, err := p.says(t, noTerminal(), c.args...)
				if err == nil || !strings.Contains(err.Error(), c.file+" would hold") {
					t.Errorf("%v\n%s", err, out)
				}
			})
		})
	}
}

func TestAWriteCutShortLeavesTheListAsItWas(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	p.hasCredential(t, "ci", "ci", ciByHand)
	restore := sopsThat(t, `case " $* " in *" set "*) for a; do [ ! -f "$a" ] || [ "${a##*/}" = .sops.yaml ] || : >"$a"; done; echo file too large >&2; exit 1 ;; esac`)
	p.keepsSecrets(t, func() {
		if out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only"); err == nil || !strings.Contains(err.Error(), "file too large") {
			t.Errorf("%v\n%s", err, out)
		}
	})
	restore()
	p.must(t, "cluster", "sync", "ci", "--files-only")
	p.accepts(t, map[string]string{strangersUser: strangersPassword, "ci": ciByHand})
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p.path(ingestList)), ".autark8s-secret-*")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
}

func TestABrokenFileIsNotTakenForAMissingKey(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, nil)
	project.hasCredential(t, "ci", "ci", ciByHand)
	for _, file := range []string{ingestList, project.credential("ci")} {
		t.Run(file, func(t *testing.T) {
			p := project.copied(t)
			writeFile(t, p.path(file), "")
			p.keepsSecrets(t, func() {
				out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only")
				if err == nil || !strings.Contains(err.Error(), file+" can't be read, and not for want of a key") {
					t.Errorf("%v\n%s", err, out)
				}
			})
		})
	}
}

func TestTwoWritersWithOneUserStopTheCommand(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci", "prod")
	stubPlaybook(t)
	for user, c := range map[string]struct {
		file     string
		commands [][]string
	}{
		"hosts": {hostsPasswordFile, [][]string{{"observability", "set", "--cluster", "mon", "--apply"}, {"host", "configure", "host-1", "--apply"}}},
		"prod":  {project.credential("prod"), [][]string{{"cluster", "sync", "prod", "--files-only"}, {"cluster", "sync", "mon", "--files-only"}}},
	} {
		t.Run(user, func(t *testing.T) {
			p := project.copied(t)
			p.hasCredential(t, "ci", user, ciByHand)
			p.hasReceiver(t, map[string]string{user: ciByHand})
			if user == "prod" {
				p.hasCredential(t, "prod", "prod", strangersPassword)
			}
			for _, command := range c.commands {
				p.unchanged(t, func() {
					out, err := p.says(t, noTerminal(), command...)
					if err == nil || !strings.Contains(err.Error(), "two writers send as the user "+user) || !strings.Contains(err.Error(), p.credential("ci")) || !strings.Contains(err.Error(), c.file) {
						t.Errorf("%v: %v\n%s", command, err, out)
					}
				})
			}
		})
	}

	t.Run("unless its line stays as it is", func(t *testing.T) {
		p := project.copied(t)
		p.hasCredential(t, "ci", "prod", ciByHand)
		p.hasCredential(t, "prod", "prod", ciByHand)
		p.hasReceiver(t, map[string]string{"prod": ciByHand})
		p.keepsSecrets(t, func() { p.must(t, "cluster", "sync", "prod", "--files-only") })
	})

	t.Run("unless the other sends nothing", func(t *testing.T) {
		p := project.copied(t)
		p.hasCredential(t, "ci", "prod", ciByHand)
		p.hasCredential(t, "prod", "prod", strangersPassword)
		p.hasReceiver(t, map[string]string{"prod": ciByHand})
		p.sendsNothing(t, "ci")
		p.must(t, "cluster", "sync", "prod", "--files-only")
		p.accepts(t, map[string]string{"prod": strangersPassword})
	})
}

func TestAClusterWithoutADerivedAlloyGetsNoPassword(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	for name, given := range map[string]func(p ingestProject){
		"it sends nothing": func(p ingestProject) { p.sendsNothing(t, "ci") },
		"it lists Alloy itself": func(p ingestProject) {
			p.edit(t, "kubernetes/ci/controllers/kustomization.yaml", func(k map[string]any) {
				k["resources"] = append(k["resources"].([]any), "../../autark8s/controllers/alloy")
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			p.hostsHavePassword(t, hostsByHand)
			p.hasReceiver(t, map[string]string{"hosts": hostsByHand})
			given(p)
			p.keepsSecrets(t, func() { p.must(t, "observability", "set", "--cluster", "mon", "--apply") })
		})
	}
}

// sendsNothing states that the cluster has no signals.
func (p ingestProject) sendsNothing(t *testing.T, cluster string) {
	t.Helper()
	p.edit(t, topology(cluster), func(c map[string]any) { c["telemetry"] = map[string]any{"signals": []any{}} })
}

func TestAFileOfTwoSecretsIsRefused(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasReceiver(t, nil)
	project.hasCredential(t, "ci", "ci", ciByHand)
	for _, file := range []string{ingestList, project.credential("ci")} {
		t.Run(file, func(t *testing.T) {
			p := project.copied(t)
			encrypt := exec.Command("sops", "--config", p.path(".sops.yaml"), "encrypt", "--filename-override", file, "--input-type", "yaml", "--output-type", "yaml", "/dev/stdin")
			encrypt.Stdin = strings.NewReader("kind: Secret\nmetadata: { name: another }\nstringData: { a: b }\n---\nkind: Secret\nstringData: { .htpasswd: \"x:y\", username: ci, password: p }\n")
			encrypt.Dir = p.root
			out, err := encrypt.Output()
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, p.path(file), string(out))
			p.keepsSecrets(t, func() {
				out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only")
				if err == nil || !strings.Contains(err.Error(), file+" holds more than one YAML document") {
					t.Errorf("%v\n%s", err, out)
				}
			})
		})
	}
}

func TestACheckAskedOfAnsibleIsADryRun(t *testing.T) {
	p := newPasswordProject(t, "mon")
	p.hasReceiver(t, nil)
	for _, verb := range []string{"configure", "install"} {
		for _, flag := range []string{"--check", "--che", "-C", "-Cv", "-vDC", "-bCe{}", "--list-tasks", "--syntax-check"} {
			runs := stubPlaybook(t)
			p.unchanged(t, func() { p.must(t, "host", verb, "host-1", "--apply", "--", flag) })
			if raw, err := os.ReadFile(runs); err != nil || string(raw) != "dry without\n" {
				t.Errorf("%s %s runs %q (%v)", verb, flag, raw, err)
			}
		}
	}
	for _, args := range [][]string{{"-vv"}, {"-tCh"}, {"-e", "Ch=1"}, {"-lC"}, {"--connection", "ssh"}} {
		p, runs := p.copied(t), stubPlaybook(t)
		p.must(t, append([]string{"host", "configure", "host-1", "--apply", "--"}, args...)...)
		if raw, err := os.ReadFile(runs); err != nil || string(raw) != "real with\n" {
			t.Errorf("%v runs %q (%v)", args, raw, err)
		}
	}
}

func TestSecretsWrittenAsDataAreRead(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasReceiver(t, nil)
	p.asData(t, p.credential("ci"), "alloy", "alloy-ingest", map[string]string{"username": "ci", "password": ciByHand})
	p.asData(t, ingestList, "lgtm", "ingest-htpasswd", map[string]string{".htpasswd": strangersUser + ":" + hashed(strangersPassword)})
	credential := p.secretsOf(t)[p.path(p.credential("ci"))]
	p.must(t, "cluster", "sync", "ci", "--files-only")
	if p.secretsOf(t)[p.path(p.credential("ci"))] != credential {
		t.Error("the credential is not as it was")
	}
	list, err := base64.StdEncoding.DecodeString(p.opened(t, ingestList, `["data"][".htpasswd"]`))
	if want := strangersUser + ":" + hashed(strangersPassword) + "\nci:" + hashed(ciByHand) + "\n"; err != nil || string(list) != want {
		t.Errorf("the list is %q, want %q (%v)", list, want, err)
	}
}

// asData writes a Secret whose values are under data, in base64.
func (p ingestProject) asData(t *testing.T, file, namespace, name string, values map[string]string) {
	t.Helper()
	data := map[string]string{}
	for key, value := range values {
		data[key] = base64.StdEncoding.EncodeToString([]byte(value))
	}
	p.encrypted(t, file, namespace, name, "data", data)
}

// encrypted writes a Secret with the values as they are given, under the block.
func (p ingestProject) encrypted(t *testing.T, file, namespace, name, block string, values map[string]string) {
	t.Helper()
	plain, err := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]string{"name": name, "namespace": namespace}, block: values})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.path(file)), 0o755); err != nil {
		t.Fatal(err)
	}
	encrypt := exec.Command("sops", "--config", p.path(".sops.yaml"), "encrypt", "--filename-override", file, "--input-type", "yaml", "--output-type", "yaml", "/dev/stdin")
	encrypt.Stdin, encrypt.Dir = strings.NewReader(string(plain)), p.root
	out, err := encrypt.Output()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, p.path(file), string(out))
}

func TestAHostRunNamesTheIngestsListOnlyWhenItWritesIt(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasIngest(t, map[string]any{"cluster": "mon"})
	stubPlaybook(t)
	for name, lgtm := range map[string]bool{"with LGTM": true, "before LGTM": false} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			if lgtm {
				p.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
			}
			out := p.must(t, "host", "configure", "host-1", "--apply")
			if !strings.Contains(out, "commit and push") || strings.Contains(out, "Flux gives the ingest its list of users") != lgtm {
				t.Errorf("says:\n%s", out)
			}
		})
	}
}

func TestACredentialWithAnotherUserSaysWhereItsAlertsGo(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	p.hasCredential(t, "ci", "farm", ciByHand)
	out := p.must(t, "cluster", "sync", "ci", "--files-only")
	if !strings.Contains(out, "kubernetes/mon/apps/lgtm/alertmanager/farm.yaml") {
		t.Errorf("does not say where the tenant farm needs a config:\n%s", out)
	}
}

func TestACredentialWithTheUserOfATenantNeedsNoConfig(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci", "prod")
	for _, user := range []string{"prod", "hosts"} {
		t.Run(user, func(t *testing.T) {
			p := project.copied(t)
			p.hostsHavePassword(t, ciByHand)
			p.hasCredential(t, "prod", "prod", ciByHand)
			p.hasReceiver(t, map[string]string{"prod": ciByHand, "hosts": ciByHand})
			p.hasCredential(t, "ci", user, ciByHand)
			out := p.must(t, "cluster", "sync", "ci", "--files-only")
			if !strings.Contains(out, "those of the tenant "+user) || strings.Contains(out, "alertmanager/"+user+".yaml, or") {
				t.Errorf("says of the tenant %s:\n%s", user, out)
			}
		})
	}
}
