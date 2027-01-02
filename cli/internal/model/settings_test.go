// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestMain(m *testing.M) { tooltest.Main(m) }

// recipient is the public half of a new throwaway age key.
func recipient(t *testing.T) string {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id.Recipient().String()
}

// sshKey is a made-up SSH public key; fill tells two apart.
func sshKey(fill byte) string {
	const kind = "ssh-ed25519"
	blob := append(binary.BigEndian.AppendUint32(nil, uint32(len(kind))), kind...)
	blob = binary.BigEndian.AppendUint32(blob, 32)
	for range 32 {
		blob = append(blob, fill)
	}
	return kind + " " + base64.StdEncoding.EncodeToString(blob)
}

// settingsProject is a Git repository whose autark8s.yaml is text.
func settingsProject(t *testing.T, text string) string {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	writeFile(t, root, project.File, text)
	return root
}

func openSettings(t *testing.T, root string) (*Project, *Settings) {
	t.Helper()
	p := Open(root)
	s, err := p.Settings()
	if err != nil {
		t.Fatal(err)
	}
	return p, s
}

func textOf(t *testing.T, root, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// holds fails unless autark8s.yaml holds the data of want.
func holds(t *testing.T, root, want string) {
	t.Helper()
	var got, wanted any
	if err := errors.Join(yaml.Unmarshal([]byte(textOf(t, root, project.File)), &got), yaml.Unmarshal([]byte(want), &wanted)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, wanted) {
		t.Errorf("autark8s.yaml holds %v, want %v", got, wanted)
	}
}

// noSOPS fails when the project has a SOPS configuration.
func noSOPS(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, project.SOPSFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s: %v, want none", project.SOPSFile, err)
	}
}

func refused(t *testing.T, err error, says string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), says) {
		t.Errorf("error %v, want a refusal that says %q", err, says)
	}
}

func repoAt(t *testing.T, url string) project.Repo {
	t.Helper()
	u, err := gitrepo.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	return project.Repo{URL: u, KnownHosts: []string{"git.example.com ssh-ed25519 AAAA"}}
}

func TestAnUnknownFieldRefusesEveryReadAndChangeOfASetting(t *testing.T) {
	text := "admns: {ada: {age_key: " + recipient(t) + "}}\nrepo: {url: ssh://git@git.example.com/o/p}\ndns: {infra: {zone: infra.example.com}}\n"
	for name, use := range map[string]func(*Settings) error{
		"adding an admin's age key": func(s *Settings) error {
			_, err := s.AddAdmin("eve", project.AdminKeys{Age: recipient(t)})
			return err
		},
		"adding an admin's SSH key": func(s *Settings) error {
			_, err := s.AddAdmin("eve", project.AdminKeys{SSH: sshKey(1)})
			return err
		},
		"the keys":         func(s *Settings) error { _, err := s.Keys(); return err },
		"the keys' faults": func(s *Settings) error { _, err := s.KeyProblems(true, true); return err },
		"the repository":   func(s *Settings) error { _, err := s.Repo(); return err },
		"the ingest":       func(s *Settings) error { _, err := s.SetIngest(project.Ingest{Cluster: "mon"}); return err },
	} {
		t.Run(name, func(t *testing.T) {
			root := settingsProject(t, text)
			_, s := openSettings(t, root)
			refused(t, use(s), "admns")
			if err := s.Save(); err != nil || textOf(t, root, project.File) != text {
				t.Errorf("a save after the refusal: %v, and the file is\n%s", err, textOf(t, root, project.File))
			}
		})
	}
}

func TestAMisspelledClustersRefusesTheKeysTheSecretsAreEncryptedTo(t *testing.T) {
	root := settingsProject(t, "admins: {ada: {age_key: "+recipient(t)+"}}\nclustrs: {ci: {age_key: "+recipient(t)+"}}\n")
	_, s := openSettings(t, root)
	_, err := s.Keys()
	refused(t, err, "clustrs")
	_, _, err = s.SaveWithSecrets(context.Background(), tooltest.Env(t, root))
	refused(t, err, "clustrs")
	noSOPS(t, root)
}

func TestARepairGoesPastAnUnknownField(t *testing.T) {
	ada, bob := recipient(t), recipient(t)
	text := "admns: {}\nadmins: {ada: {age_key: " + ada + "}, bob: {age_key: " + bob + "}}\n" +
		"repo: {url: ssh://git@git.example.com/o/old}\nobservability: {ingest: {cluster: mon}}\n"
	for name, c := range map[string]struct {
		repair func(*Settings) error
		want   string
	}{
		"admin remove": {func(s *Settings) error { _, err := s.RemoveAdmin("bob"); return err },
			"admns: {}\nadmins: {ada: {age_key: " + ada + "}}\nrepo: {url: ssh://git@git.example.com/o/old}\nobservability: {ingest: {cluster: mon}}\n"},
		"repo set": {func(s *Settings) error { return s.SetRepo(repoAt(t, "ssh://git@git.example.com/o/new")) },
			"admns: {}\nadmins: {ada: {age_key: " + ada + "}, bob: {age_key: " + bob + "}}\nrepo: {url: ssh://git@git.example.com/o/new, known_hosts: [git.example.com ssh-ed25519 AAAA]}\nobservability: {ingest: {cluster: mon}}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := settingsProject(t, text)
			p, s := openSettings(t, root)
			if err := errors.Join(c.repair(s), s.Save()); err != nil {
				t.Fatal(err)
			}
			holds(t, root, c.want)
			if !strings.Contains(p.Elsewhere(), project.File) {
				t.Errorf("the warning is %q, want one that names the file", p.Elsewhere())
			}
		})
	}
}

func TestRemovingAnAdminBesideAnUnknownFieldSavesAndRefusesTheSecrets(t *testing.T) {
	ada := recipient(t)
	root := settingsProject(t, "clustrs: {}\nadmins: {ada: {age_key: "+ada+"}, bob: {age_key: "+recipient(t)+"}}\n")
	_, s := openSettings(t, root)
	if _, err := s.RemoveAdmin("bob"); err != nil {
		t.Fatal(err)
	}
	_, saved, err := s.SaveWithSecrets(context.Background(), tooltest.Env(t, root))
	if !saved {
		t.Error("the removal was not saved")
	}
	refused(t, err, "clustrs")
	refused(t, err, "secret sync")
	holds(t, root, "clustrs: {}\nadmins: {ada: {age_key: "+ada+"}}\n")
	noSOPS(t, root)
}

func TestAFaultInASectionTheChangeDoesNotUseIsAWarning(t *testing.T) {
	for _, text := range []string{"dns: {infra: {zone: 7}}\n", "clusters: []\n"} {
		root := settingsProject(t, text)
		p, s := openSettings(t, root)
		_, err := s.AddAdmin("ada", project.AdminKeys{SSH: sshKey(1)})
		if err := errors.Join(err, s.Save()); err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		holds(t, root, text+"admins: {ada: {ssh_key: "+sshKey(1)+"}}\n")
		if !strings.Contains(p.Elsewhere(), project.File) {
			t.Errorf("%s: the warning is %q", text, p.Elsewhere())
		}
	}
}

func TestTheKeysHaveNoFaultOnlyWhenTheirSectionsPass(t *testing.T) {
	for text, says := range map[string]string{
		"admins: {bob: {age_keys: x}}\n":  "/admins/bob",
		"clusters: {ci: {age_keys: x}}\n": "/clusters/ci",
	} {
		_, s := openSettings(t, settingsProject(t, text))
		_, err := s.KeyProblems(true, true)
		refused(t, err, says)
	}
	p, s := openSettings(t, settingsProject(t, "clusters: []\n"))
	if problems, err := s.KeyProblems(true, false); err != nil || len(problems) != 0 || p.Elsewhere() == "" {
		t.Errorf("the SSH keys beside bad clusters: %v, %v, warning %q", problems, err, p.Elsewhere())
	}
}

func TestAFaultInWhatAChangeOrAReadUsesIsRefused(t *testing.T) {
	addsAgeKey := func(s *Settings) error {
		_, err := s.AddAdmin("eve", project.AdminKeys{Age: recipient(t)})
		return err
	}
	repo := func(s *Settings) error { _, err := s.Repo(); return err }
	for name, c := range map[string]struct {
		text string
		use  func(*Settings) error
		says string
	}{
		"a cluster, when an age key is added": {"clusters: {ci: {age_keys: x}}\n", addsAgeKey, "age_keys"},
		"a misspelt repo, not a missing one":  {"rpo: {url: ssh://git@git.example.com/o/p}\n", repo, "rpo"},
		"a misspelt section, when the ingest goes": {"obsrvability: {}\nobservability: {ingest: {cluster: mon}}\n",
			func(s *Settings) error { _, err := s.UnsetIngest(); return err }, "obsrvability"},
		"the repository":                       {"repo: {url: ssh://git@git.example.com/o/p, known_host: [x]}\n", repo, "known_host"},
		"the DNS that gives the ingest a name": {"dns: {infra: {zone: infra.example.com, providr: x}}\n", func(s *Settings) error { _, err := s.SetIngest(project.Ingest{Cluster: "mon"}); return err }, "providr"},
	} {
		t.Run(name, func(t *testing.T) {
			root := settingsProject(t, c.text)
			_, s := openSettings(t, root)
			refused(t, c.use(s), "additional properties '"+c.says+"' not allowed")
			if err := s.Save(); err != nil || textOf(t, root, project.File) != c.text {
				t.Errorf("a save after the refusal: %v, and the file is\n%s", err, textOf(t, root, project.File))
			}
		})
	}
}

func TestAFaultInWhatTheSecretsNeedRefusesBeforeTheWrite(t *testing.T) {
	ada, bob := recipient(t), recipient(t)
	for name, c := range map[string]struct{ text, says string }{
		"a cluster":                        {"admins: {ada: {age_key: " + ada + "}, bob: {age_key: " + bob + "}}\nclusters: {ci: {age_keys: x}}\n", "age_keys"},
		"a cluster of a bad name":          {"admins: {ada: {age_key: " + ada + "}, bob: {age_key: " + bob + "}}\nclusters: {Mon_1: {age_key: x}}\n", "age_key"},
		"an admin that stays":              {"admins: {ada: {age_key: " + ada + ", mail: x}, bob: {age_key: " + bob + "}}\n", "mail"},
		"an anchored admins":               {"&a admins: {ada: {age_key: " + ada + "}, bob: {age_key: " + bob + "}}\n", project.File},
		"the last who decrypts":            {"admins: {ada: {ssh_key: " + sshKey(1) + "}, bob: {age_key: " + bob + "}}\n", "only admin with an age key"},
		"the last, with a numeric key":     {"admins: {bob: {1: x, age_key: " + bob + "}}\n", "only admin with an age key"},
		"the last, with a key not text":    {"admins: {bob: {age_key: [" + bob + "]}}\n", "only admin with an age key"},
		"the last, beside a key not text":  {"admins: {ada: {age_key: 7}, bob: {age_key: " + bob + "}}\n", "only admin with an age key"},
		"the last, beside a cluster's key": {"admins: {bob: {age_key: " + bob + "}}\nclusters: {ci: {age_key: " + ada + "}}\n", "only admin with an age key"},
		"no readable entry, and no other":  {"admins: {bob: [" + bob + "]}\n", "can't tell"},
	} {
		t.Run(name, func(t *testing.T) {
			root := settingsProject(t, c.text)
			_, s := openSettings(t, root)
			_, err := s.RemoveAdmin("bob")
			refused(t, err, c.says)
			if textOf(t, root, project.File) != c.text {
				t.Error("the file changed")
			}
		})
	}
}

func TestABadNameUnderClustersStopsNoChangeOfTheKeys(t *testing.T) {
	ada, bob, stray := recipient(t), recipient(t), recipient(t)
	root := settingsProject(t, "admins: {ada: {age_key: "+ada+"}, bob: {age_key: "+bob+"}}\nclusters: {Mon_1: {age_key: "+stray+"}}\n")
	_, s := openSettings(t, root)
	if _, err := s.RemoveAdmin("bob"); err != nil {
		t.Fatal(err)
	}
	if _, saved, err := s.SaveWithSecrets(context.Background(), tooltest.Env(t, root)); err != nil || !saved {
		t.Fatalf("saved %v, %v", saved, err)
	}
	if config := textOf(t, root, project.SOPSFile); strings.Contains(config, bob) || !strings.Contains(config, stray) {
		t.Errorf("the SOPS configuration is\n%s", config)
	}
}

func TestRemovingAnAdminDoesNotJudgeTheAdmin(t *testing.T) {
	ada := recipient(t)
	for name, c := range map[string]struct {
		bob       string
		hadAgeKey bool // also where it can't be told
	}{
		"a bad SSH key":              {"{ssh_key: nonsense, mail: x}", false},
		"nothing":                    {"", false},
		"a list":                     {"[1]", true},
		"a numeric key and age key":  {"{1: x, age_key: " + recipient(t) + "}", true},
		"a numeric key alone":        {"{1: x}", false},
		"an age key that is no text": {"{age_key: 7}", true},
	} {
		t.Run(name, func(t *testing.T) {
			root := settingsProject(t, "admins:\n  ada: {age_key: "+ada+"}\n  bob: "+c.bob+"\n")
			_, s := openSettings(t, root)
			removed, err := s.RemoveAdmin("bob")
			if err := errors.Join(err, s.Save()); err != nil {
				t.Fatal(err)
			}
			if want := (AdminRemoved{Removed: true, HadAgeKey: c.hadAgeKey, Left: []string{"ada"}}); !reflect.DeepEqual(removed, want) {
				t.Errorf("%+v, want %+v", removed, want)
			}
			holds(t, root, "admins: {ada: {age_key: "+ada+"}}\n")
		})
	}
}

func TestASharedAgeKeyIsTakenOutUnderOneNameAndKeptUnderTheLast(t *testing.T) {
	key := recipient(t)
	root := settingsProject(t, "admins: {ada: {age_key: "+key+"}, eve: {age_key: "+key+"}}\nclusters: {ci: {age_key: "+recipient(t)+"}}\n")
	_, s := openSettings(t, root)
	removed, err := s.RemoveAdmin("ada")
	if err != nil || !removed.HadAgeKey {
		t.Fatalf("%+v, %v", removed, err)
	}
	if _, saved, err := s.SaveWithSecrets(context.Background(), tooltest.Env(t, root)); err != nil || !saved {
		t.Fatalf("saved %v, %v", saved, err)
	}
	settings, config := textOf(t, root, project.File), textOf(t, root, project.SOPSFile)
	if !strings.Contains(config, key) {
		t.Errorf("eve can't decrypt with\n%s", config)
	}
	_, s = openSettings(t, root)
	_, err = s.RemoveAdmin("eve")
	refused(t, err, "only admin with an age key")
	if textOf(t, root, project.File) != settings || textOf(t, root, project.SOPSFile) != config {
		t.Error("the refused removal changed a file")
	}
}

func TestNeitherKeyIsWrittenWhenOneIsRefused(t *testing.T) {
	ada := recipient(t)
	text := "admins: {ada: {age_key: " + ada + "}}\n"
	root := settingsProject(t, text)
	_, s := openSettings(t, root)
	_, err := s.AddAdmin("eve", project.AdminKeys{SSH: sshKey(2), Age: ada})
	refused(t, err, "ada's")
	if err := s.Save(); err != nil || textOf(t, root, project.File) != text {
		t.Errorf("%v, and the file is\n%s", err, textOf(t, root, project.File))
	}
}

func TestRemovingAnAdminWhoIsNotThereChangesNothing(t *testing.T) {
	text := "admins: {ada: {ssh_key: " + sshKey(1) + "}}\n"
	root := settingsProject(t, text)
	_, s := openSettings(t, root)
	removed, err := s.RemoveAdmin("eve")
	if err := errors.Join(err, s.Save()); err != nil {
		t.Fatal(err)
	}
	if removed.Removed || textOf(t, root, project.File) != text {
		t.Errorf("%+v, and the file is\n%s", removed, textOf(t, root, project.File))
	}
}

func TestAnAdminAMergeGivesIsNotRemoved(t *testing.T) {
	text := "x-team: &team\n  ada:\n    ssh_key: " + sshKey(1) + "\nadmins:\n  <<: *team\n"
	root := settingsProject(t, text)
	_, s := openSettings(t, root)
	if removed, err := s.RemoveAdmin("ada"); err == nil || removed.Removed {
		t.Errorf("%+v, %v; want a refusal", removed, err)
	}
	if textOf(t, root, project.File) != text {
		t.Error("the file changed")
	}
}

func TestAddingAnAdminWritesTheKeysAndTheSOPSConfiguration(t *testing.T) {
	root := settingsProject(t, "admins: {}\n")
	if err := os.Chmod(filepath.Join(root, project.File), 0o600); err != nil {
		t.Fatal(err)
	}
	key, env := recipient(t), tooltest.Env(t, root)
	for i, want := range []project.AdminKeys{{SSH: sshKey(1), Age: key}, {}} {
		_, s := openSettings(t, root)
		added, err := s.AddAdmin("123", project.AdminKeys{SSH: sshKey(1) + " ada@laptop", Age: key})
		if err != nil || added != want {
			t.Fatalf("run %d added %+v, %v; want %+v", i, added, err, want)
		}
		synced, saved, err := s.SaveWithSecrets(context.Background(), env)
		if err != nil || saved != (i == 0) || synced.ConfigChanged != (i == 0) {
			t.Errorf("run %d: saved %v, %+v, %v", i, saved, synced, err)
		}
	}
	holds(t, root, "admins: {'123': {ssh_key: "+sshKey(1)+", age_key: "+key+"}}\n")
	if !strings.Contains(textOf(t, root, project.SOPSFile), key) {
		t.Error("the SOPS configuration has no such key")
	}
	if info, err := os.Stat(filepath.Join(root, project.File)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v, %v", info, err)
	}
}

func TestSavingAKeyThatIsThereAlreadyFinishesAnInterruptedSync(t *testing.T) {
	key := recipient(t)
	root := settingsProject(t, "admins: {ada: {age_key: "+key+"}}\n")
	_, s := openSettings(t, root)
	if _, err := s.AddAdmin("ada", project.AdminKeys{Age: key}); err != nil {
		t.Fatal(err)
	}
	if synced, saved, err := s.SaveWithSecrets(context.Background(), tooltest.Env(t, root)); err != nil || saved || !synced.ConfigChanged {
		t.Errorf("saved %v, %+v, %v", saved, synced, err)
	}
}

func TestRemovingAnAdminTakesTheKeyOutOfTheSOPSConfiguration(t *testing.T) {
	ada, bob := recipient(t), recipient(t)
	root := settingsProject(t, "admins: {ada: {age_key: "+ada+"}, bob: {age_key: "+bob+"}}\n")
	writeFile(t, root, project.SOPSFile, "# "+bob+"\n")
	_, s := openSettings(t, root)
	removed, err := s.RemoveAdmin("bob")
	if err != nil || !removed.HadAgeKey {
		t.Fatalf("%+v, %v", removed, err)
	}
	if _, saved, err := s.SaveWithSecrets(context.Background(), tooltest.Env(t, root)); err != nil || !saved {
		t.Fatalf("saved %v, %v", saved, err)
	}
	if config := textOf(t, root, project.SOPSFile); strings.Contains(config, bob) || !strings.Contains(config, ada) {
		t.Errorf("the SOPS configuration is\n%s", config)
	}
}

func TestAValueTheFileHasIsNoChange(t *testing.T) {
	root := settingsProject(t, "admins: { ada: { ssh_key: '"+sshKey(1)+"' } }\n")
	_, s := openSettings(t, root)
	for _, admin := range []struct {
		name  string
		key   byte
		dirty bool
	}{{"ada", 1, false}, {"eve", 2, true}} {
		if _, err := s.AddAdmin(admin.name, project.AdminKeys{SSH: sshKey(admin.key)}); err != nil {
			t.Fatal(err)
		}
		if s.Dirty() != admin.dirty {
			t.Errorf("after %s the change is %t, want %t", admin.name, s.Dirty(), admin.dirty)
		}
	}
	saved, err := s.SaveFile()
	if err != nil || !slices.Equal(saved.Changed, []string{filepath.Join(root, project.File)}) || s.Dirty() {
		t.Errorf("saved %v: %v", saved, err)
	}
}

func TestSavingSettingsLeavesTheOldFileWholeForAnOpenReader(t *testing.T) {
	const oldText = "repo: {url: ssh://git@git.example.com/o/old, known_hosts: [git.example.com ssh-ed25519 AAAA]}\n"
	const newText = "repo: {url: \"ssh://git@git.example.com/o/new\", known_hosts: [git.example.com ssh-ed25519 AAAA]}\n"
	root := settingsProject(t, oldText)
	path := filepath.Join(root, project.File)
	const target = "settings.yaml"
	targetPath := filepath.Join(root, target)
	if err := os.Rename(path, targetPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(targetPath, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()

	_, s := openSettings(t, root)
	if err := s.SetRepo(repoAt(t, "ssh://git@git.example.com/o/new")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}

	if got, err := io.ReadAll(old); err != nil || string(got) != oldText {
		t.Errorf("the open reader got %q, %v, want %q", got, err, oldText)
	}
	if got := textOf(t, root, target); got != newText {
		t.Errorf("the target holds %q, want %q", got, newText)
	}
	if got, err := os.Readlink(path); err != nil || got != target {
		t.Errorf("the link points to %q, %v, want %q", got, err, target)
	}
	if info, err := os.Stat(targetPath); err != nil {
		t.Error(err)
	} else if info.Mode().Perm() != 0o640 {
		t.Errorf("the target mode is %o, want 640", info.Mode().Perm())
	}
}

func TestAFileThatChangedSinceItWasReadIsKept(t *testing.T) {
	root := settingsProject(t, "admins: {}\n")
	_, s := openSettings(t, root)
	if _, err := s.AddAdmin("ada", project.AdminKeys{SSH: sshKey(1)}); err != nil {
		t.Fatal(err)
	}
	const now = "admins: {}\ndns: {}\n"
	writeFile(t, root, project.File, now)
	refused(t, s.Check(), "run this again")
	refused(t, s.Save(), "run this again")
	if textOf(t, root, project.File) != now {
		t.Error("the file was overwritten")
	}
}

func TestTheSecretsAreNotSyncedToKeysThatChangedSinceTheyWereRead(t *testing.T) {
	ada, bob := recipient(t), recipient(t)
	root := settingsProject(t, "admins: {ada: {age_key: "+ada+"}, bob: {age_key: "+bob+"}}\n")
	_, s := openSettings(t, root)
	if added, err := s.AddAdmin("ada", project.AdminKeys{Age: ada}); err != nil || added != (project.AdminKeys{}) {
		t.Fatalf("added %+v, %v", added, err)
	}
	writeFile(t, root, project.File, "admins: {ada: {age_key: "+ada+"}}\n")
	_, _, err := s.SaveWithSecrets(context.Background(), tooltest.Env(t, root))
	refused(t, err, "run this again")
	noSOPS(t, root)
}

func TestSettingsThatAreNotOneYAMLDocumentAreRefused(t *testing.T) {
	for text, says := range map[string]string{"admins: {}\n---\nadmins: {}\n": "one YAML document", "admins:\n\tada: x\n": "line 2"} {
		_, err := Open(settingsProject(t, text)).Settings()
		refused(t, err, says)
	}
}

func TestTheRepositoryIsReplacedWhateverItsURLWas(t *testing.T) {
	for _, before := range []string{"", "repo: {url: nonsense}\n", "repo: {url: ssh://git@git.example.com/o/old, known_hosts: [old]}\n"} {
		root := settingsProject(t, before)
		_, s := openSettings(t, root)
		if err := errors.Join(s.SetRepo(repoAt(t, "ssh://git@git.example.com/o/new")), s.Save()); err != nil {
			t.Errorf("%q: %v", before, err)
			continue
		}
		holds(t, root, "repo: {url: ssh://git@git.example.com/o/new, known_hosts: [git.example.com ssh-ed25519 AAAA]}\n")
	}
}

func TestStatingTheIngestSaysWhatItReplaces(t *testing.T) {
	const zone = "dns: {infra: {zone: infra.example.com}}\n"
	mon, out := project.Ingest{Cluster: "mon"}, project.Ingest{URL: "https://o11y.example.net"}
	for name, c := range map[string]struct {
		before, after string
		to            project.Ingest
		want          IngestChange
	}{
		"a first one":            {"", "observability: {ingest: {cluster: mon}}\n", mon, IngestChange{Is: "https://mon.infra.example.com"}},
		"another":                {"observability: {ingest: {cluster: mon}}\n", "observability: {ingest: {url: https://o11y.example.net}}\n", out, IngestChange{From: mon, Was: "https://mon.infra.example.com", Is: out.URL}},
		"in place of a bad name": {"observability: {ingest: {cluster: Mon_1}}\n", "observability: {ingest: {cluster: mon}}\n", mon, IngestChange{From: project.Ingest{Cluster: "Mon_1"}, Was: "https://Mon_1.infra.example.com", Is: "https://mon.infra.example.com"}},
		"none":                   {"observability: {ingest: {cluster: Mon_1}}\n", "", project.Ingest{}, IngestChange{From: project.Ingest{Cluster: "Mon_1"}, Was: "https://Mon_1.infra.example.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := settingsProject(t, zone+c.before)
			_, s := openSettings(t, root)
			var got IngestChange
			var err error
			if c.to.Stated() {
				got, err = s.SetIngest(c.to)
			} else {
				got, err = s.UnsetIngest()
			}
			if err := errors.Join(err, s.Save()); err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
			holds(t, root, zone+c.after)
		})
	}
}

func TestAnIngestWithItsAddressNeedsNoZone(t *testing.T) {
	root := settingsProject(t, "dns: {infra: {}}\nobservability: {ingest: {cluster: mon}}\n")
	p, s := openSettings(t, root)
	if _, err := s.SetIngest(project.Ingest{Cluster: "mon", URL: "https://o11y.example.net"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Elsewhere(), project.File) {
		t.Errorf("the warning is %q", p.Elsewhere())
	}
}

func TestAnIngestThatCannotBeOneIsNotStated(t *testing.T) {
	for name, c := range map[string]struct {
		text, says string
		to         project.Ingest
	}{
		"a bad name":                {"dns: {infra: {zone: infra.example.com}}\n", "can't be the ingest", project.Ingest{Cluster: "mon-"}},
		"no zone for its address":   {"admins: {}\n", "dns.infra.zone", project.Ingest{Cluster: "mon"}},
		"an empty cluster in place": {"observability: {ingest: {cluster: ''}}\n", "correct it by hand", project.Ingest{URL: "https://o11y.example.net"}},
	} {
		root := settingsProject(t, c.text)
		_, s := openSettings(t, root)
		_, err := s.SetIngest(c.to)
		refused(t, err, c.says)
		if err := s.Save(); err != nil || textOf(t, root, project.File) != c.text {
			t.Errorf("%s: %v, or the file changed", name, err)
		}
	}
}

func TestAddingAnAdminRefusesAKeyThatIsNotOne(t *testing.T) {
	const text = "admins: {}\n"
	age, ssh := recipient(t), sshKey(1)
	for name, c := range map[string]struct {
		keys project.AdminKeys
		says string
	}{
		"an age key with a letter added":   {project.AdminKeys{Age: age + "q"}, "not an age recipient"},
		"an age key cut short":             {project.AdminKeys{Age: age[:len(age)-1]}, "not an age recipient"},
		"an age key of another prefix":     {project.AdminKeys{Age: "agf1" + age[len("age1"):]}, "not an age recipient"},
		"an SSH key with a letter added":   {project.AdminKeys{SSH: ssh + "A"}, "not a ssh-ed25519 key"},
		"an SSH key cut short":             {project.AdminKeys{SSH: ssh[:len(ssh)-4]}, "not a ssh-ed25519 key"},
		"an SSH key of another prefix":     {project.AdminKeys{SSH: "ssh-ed25518" + ssh[len("ssh-ed25519"):]}, "not a kind"},
		"a good SSH key and a bad age key": {project.AdminKeys{SSH: ssh, Age: age + "q"}, "not an age recipient"},
	} {
		t.Run(name, func(t *testing.T) {
			root := settingsProject(t, text)
			_, s := openSettings(t, root)
			_, err := s.AddAdmin("ada", c.keys)
			refused(t, err, c.says)
			if err := s.Save(); err != nil || textOf(t, root, project.File) != text {
				t.Errorf("%v, and the file is\n%s", err, textOf(t, root, project.File))
			}
			noSOPS(t, root)
		})
	}
}

func TestTheDefaultStateAndAClusterKeyAreStatedAndSaved(t *testing.T) {
	root := settingsProject(t, "dns: { infra: { zone: infra.example.com } } # ours\n")
	_, s := openSettings(t, root)
	if stated, err := s.DefaultState(); err != nil || stated != nil {
		t.Fatalf("a project without one states %+v, %v", stated, err)
	}
	backend := project.StateBackend{S3: &project.S3State{Bucket: "20261227", Endpoint: "https://s3.example.com", Region: "region-1"}}
	if err := s.SetDefaultState(backend); err != nil {
		t.Fatal(err)
	}
	key := recipient(t)
	if err := s.SetClusterKey("ci", key); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	_, saved := openSettings(t, root)
	if stated, err := saved.DefaultState(); err != nil || stated == nil || *stated.S3 != *backend.S3 {
		t.Errorf("the default is %+v, %v", stated, err)
	}
	if keys, err := saved.Keys(); err != nil || keys.Clusters["ci"].AgeKey != key {
		t.Errorf("the keys are %+v, %v", keys, err)
	}
	if text := textOf(t, root, project.File); !strings.Contains(text, "# ours") {
		t.Errorf("the comment is gone:\n%s", text)
	}
}

func TestADefaultStateOfTheOldFormNamesTheUpdate(t *testing.T) {
	_, s := openSettings(t, settingsProject(t, "state: { bucket: a }\n"))
	_, err := s.DefaultState()
	refused(t, err, "run autark8s update")
}
