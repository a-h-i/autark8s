// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// wordsForDamage are words that say that a snapshot is not whole.
var wordsForDamage = []string{"whole", "damaged", "cut short", "corrupt", "incomplete", "checksum", "sha-256", "sha256"}

// scheduled is the name talos-backup gives a snapshot of small, without its endings.
const scheduled = "small-2026-12-30T12:15:00Z"

var takenName = regexp.MustCompile(`^small-(.+)\.snap\.zst\.age$`)

// taken is the one file in the folder, which has to be named as a snapshot of small taken since the time.
func taken(t *testing.T, folder string, since time.Time) (path string, raw []byte) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the folder holds %v, want one snapshot", entries)
	}
	name := entries[0].Name()
	match := takenName.FindStringSubmatch(name)
	if match == nil {
		t.Fatalf("the file is named %q", name)
	}
	if at, err := time.Parse(time.RFC3339, match[1]); err != nil || at.Before(since.Truncate(time.Second)) || at.After(time.Now()) {
		t.Errorf("the name's time %q is not when it was taken: %v", match[1], err)
	}
	path = filepath.Join(folder, name)
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, raw
}

func onlyTheOwnerReads(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("%s has the mode %o", path, info.Mode().Perm())
	}
}

// place writes a file into a folder of its own, which is not the current one, and returns its path.
func place(t *testing.T, name string, raw []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Scenario 1: a snapshot in one command.

func TestTakeLeavesOneSnapshotHereThatOnlyItsOwnerReads(t *testing.T) {
	p := newSnapshotProject(t)
	begun := time.Now()
	said, err := p.command(t, "take", "small")
	if err != nil {
		t.Fatal(said)
	}
	path, _ := taken(t, p.here, begun)
	onlyTheOwnerReads(t, path)
	contains(t, said, filepath.Base(path))
	p.leavesNoCopy(t)
}

func TestTakeEncryptsTheSnapshotForEveryAdmin(t *testing.T) {
	type maker = func(*testing.T) keyHolder
	for name, admins := range map[string][2]maker{
		"classic keys":      {classicAdmin, classicAdmin},
		"post-quantum keys": {postQuantumAdmin, postQuantumAdmin},
		"one of each":       {classicAdmin, postQuantumAdmin},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSnapshotProjectOf(t, admins[0](t), admins[1](t))
			for _, plane := range planes {
				writeFile(t, filepath.Join(p.answers, planeIP[plane], "snapshot"), string(p.saved["small-cp-1"]))
			}
			begun := time.Now()
			if said, err := p.command(t, "take", "small"); err != nil {
				t.Fatal(said)
			}
			_, file := taken(t, p.here, begun)
			for i, admin := range p.admins {
				if !bytes.Equal(openedWith(t, file, admin.identity), p.saved["small-cp-1"]) {
					t.Errorf("admin %d opens something else than the snapshot", i+1)
				}
			}
		})
	}
}

// Each connection through the API proxy can reach another control plane.
func TestTakeNamesTheControlPlaneTheSnapshotIsFrom(t *testing.T) {
	p := newSnapshotProject(t)
	begun := time.Now()
	said, err := p.command(t, "take", "small")
	if err != nil {
		t.Fatal(said)
	}
	_, file := taken(t, p.here, begun)
	snapshot := openedWith(t, file, p.admins[0].identity)
	for _, name := range planes {
		if from := bytes.Equal(snapshot, p.saved[name]); from != strings.Contains(said, name) {
			t.Errorf("the snapshot is from %s: %v, and it says:\n%s", name, from, said)
		}
	}
}

// Scenario 2: no snapshot is never mistaken for one.

func TestATakeWithoutAWholeSnapshotFailsAndLeavesNoFile(t *testing.T) {
	const damaged = `cp "$answers/damaged" "$path"` + "\n"
	for name, c := range map[string]struct {
		saves string
		says  []string
	}{
		"talosctl fails": {"echo 'error reading: rpc error: code = Unavailable' >&2\nexit 1\n", []string{"snapshot"}},
		"talosctl fails and leaves a damaged file": {damaged + "echo 'snapshot file integrity check failed. 1 errors found.' >&2\nexit 1\n", []string{"snapshot"}},
		"damaged on the way, unseen by talosctl":   {damaged + "echo \"etcd snapshot saved to \\\"$path\\\"\"\n", wordsForDamage},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSnapshotProject(t)
			whole := p.saved["small-cp-1"]
			writeFile(t, filepath.Join(p.answers, "damaged"), string(flipped(whole, len(whole)/2)))
			p.saves(t, c.saves)
			said, err := p.command(t, "take", "small")
			if err == nil {
				t.Errorf("take succeeded:\n%s", said)
			}
			saysOneOf(t, said, c.says...)
			folderHolds(t, p.here)
			p.leavesNoCopy(t)
		})
	}
}

func TestAnInterruptedTakeFailsAndLeavesNoFile(t *testing.T) {
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(signal.String(), func(t *testing.T) {
			builtCLI(t)
			p := newSnapshotProject(t)
			saving := filepath.Join(p.answers, "saving")
			p.saves(t, `head -c 100000 "$dir/snapshot" >"$path.part"
: >'`+saving+`'
exec sleep 60
`)
			cmd, here, said := p.process(t.Context(), t, "take", "small")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			ended := make(chan error, 1)
			go func() { ended <- cmd.Wait() }()
			for reached := false; !reached; {
				select {
				case <-ended:
					t.Fatalf("take ended before it asked for a snapshot:\n%s", said)
				case <-time.After(10 * time.Millisecond):
					_, err := os.Stat(saving)
					reached = err == nil
				}
			}
			// A terminal's signals reach every process of the group, and a kill reaches one.
			target := -cmd.Process.Pid
			if signal == syscall.SIGTERM {
				target = cmd.Process.Pid
			}
			if err := syscall.Kill(target, signal); err != nil {
				t.Fatal(err)
			}
			if err := <-ended; err == nil {
				t.Error("an interrupted take succeeded")
			}
			saysOneOf(t, withoutFolders(t, said.String()), "interrupt")
			folderHolds(t, here)
			p.leavesNoCopy(t)
		})
	}
}

// Scenario 3: an etcd without a leader.

func TestTakeRefusesAnEtcdWithoutALeaderAndNamesTheWayOn(t *testing.T) {
	p := newSnapshotProject(t)
	p.allPlanes(t, "no-leader")
	said, err := p.command(t, "take", "small")
	if err == nil {
		t.Errorf("take succeeded:\n%s", said)
	}
	contains(t, said, "leader", "--node")
	saysOneOf(t, said, "old", "stale", "behind", "out of date")
	folderHolds(t, p.here)
	p.leavesNoCopy(t)
}

func TestTakeFromANamedControlPlaneSavesItsStateAndSaysItHadNoLeader(t *testing.T) {
	p := newSnapshotProject(t)
	p.allPlanes(t, "gone")
	p.plane(t, "small-cp-3", "no-leader")
	begun := time.Now()
	said, err := p.command(t, "take", "small", "--node", "small-cp-3")
	if err != nil {
		t.Fatal(said)
	}
	_, file := taken(t, p.here, begun)
	if !bytes.Equal(openedWith(t, file, p.admins[0].identity), p.saved["small-cp-3"]) {
		t.Error("the file is not small-cp-3's snapshot")
	}
	contains(t, said, "small-cp-3", "leader")
}

func TestTakeFromAControlPlaneThatDoesNotAnswerFailsWithinAMinute(t *testing.T) {
	builtCLI(t)
	p := newSnapshotProject(t)
	p.allPlanes(t, "silent")
	// The runs go side by side: each can take the whole minute. The rest is for a busy machine.
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	type attempt struct {
		cmd  *exec.Cmd
		here string
		said *bytes.Buffer
	}
	attempts := map[string]attempt{}
	for name, args := range map[string][]string{"any": {"take", "small"}, "a named one": {"take", "small", "--node", "small-cp-2"}} {
		cmd, here, said := p.process(ctx, t, args...)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		attempts[name] = attempt{cmd, here, said}
	}
	for name, a := range attempts {
		err := a.cmd.Wait()
		if ctx.Err() != nil {
			t.Errorf("%s: take still ran after a minute", name)
			continue
		}
		if err == nil {
			t.Errorf("%s: take succeeded", name)
		}
		saysOneOf(t, withoutFolders(t, a.said.String()), "answer", "timed out", "time limit", "no response")
		folderHolds(t, a.here)
	}
	p.leavesNoCopy(t)
}

// Scenario 4: nobody could open it.

func TestTakeWithoutAnAdminsAgeKeyRefusesBeforeItAsksTheCluster(t *testing.T) {
	p := newSnapshotProject(t)
	writeFile(t, filepath.Join(p.root, "autark8s.yaml"), "repo: { url: \"ssh://git@github.com/o/p\" }\nadmins:\n"+
		"  ada: { ssh_key: ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl }\n")
	said, err := p.command(t, "take", "small")
	if err == nil {
		t.Errorf("take succeeded:\n%s", said)
	}
	saysOneOf(t, said, "age key", "age_key", "--age")
	if calls := p.calls(t); calls != "" {
		t.Errorf("it asked the cluster:\n%s", calls)
	}
	folderHolds(t, p.here)
}

// Scenario 5: back to a plain snapshot.

// decrypted runs decrypt on the file and holds that the snapshot is beside it, for its owner alone, and the file as it was.
func (p snapshotProject) decrypted(t *testing.T, file string, snapshot []byte) {
	t.Helper()
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if said, err := p.command(t, "decrypt", file); err != nil {
		t.Fatal(said)
	}
	plain := strings.TrimSuffix(file, ".zst.age")
	folderHolds(t, filepath.Dir(file), filepath.Base(file), filepath.Base(plain))
	got, err := os.ReadFile(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, snapshot) {
		t.Error("the plain file is not the snapshot")
	}
	onlyTheOwnerReads(t, plain)
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, before) {
		t.Errorf("the encrypted file changed: %v", err)
	}
	p.leavesNoCopy(t)
}

func TestDecryptGivesBackThePlainSnapshotOfATake(t *testing.T) {
	p := newSnapshotProject(t)
	begun := time.Now()
	if said, err := p.command(t, "take", "small", "--node", "small-cp-2"); err != nil {
		t.Fatal(said)
	}
	path, file := taken(t, p.here, begun)
	p.decrypted(t, place(t, filepath.Base(path), file), p.saved["small-cp-2"])
}

func TestDecryptGivesBackThePlainSnapshotOfTalosBackup(t *testing.T) {
	p := newSnapshotProject(t)
	snapshot := p.snapshot(t, 500)
	p.decrypted(t, place(t, scheduled+".snap.zst.age", p.encrypted(t, snapshot)), snapshot)
}

func TestDecryptFindsTheKeyWhereSopsFindsIt(t *testing.T) {
	for name, give := range map[string]func(t *testing.T, key string){
		"in SOPS_AGE_KEY": func(t *testing.T, key string) { t.Setenv("SOPS_AGE_KEY", key) },
		"in sops' own file": func(t *testing.T, key string) {
			if runtime.GOOS == "darwin" {
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), "config"))
			}
			writeFile(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "sops/age/keys.txt"), key+"\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSnapshotProject(t)
			os.Unsetenv("SOPS_AGE_KEY_FILE")
			give(t, p.admins[0].identity.String())
			if out, err := exec.Command("sops", "decrypt", filepath.Join(p.root, "talos/small/secrets.sops.yaml")).Output(); err != nil || len(out) == 0 {
				t.Fatalf("this key does not open the project's secrets: %v", err)
			}
			snapshot := p.snapshot(t, 500)
			p.decrypted(t, place(t, scheduled+".snap.zst.age", p.encrypted(t, snapshot)), snapshot)
		})
	}
}

func TestDecryptNeverReplacesAFile(t *testing.T) {
	p := newSnapshotProject(t)
	file := place(t, scheduled+".snap.zst.age", p.encrypted(t, p.snapshot(t, 500)))
	there := strings.TrimSuffix(file, ".zst.age")
	writeFile(t, there, "the person's own\n")
	said, err := p.command(t, "decrypt", file)
	if err == nil {
		t.Errorf("decrypt succeeded:\n%s", said)
	}
	contains(t, said, filepath.Base(there))
	saysOneOf(t, said, "exist", "already", "is there")
	if got, err := os.ReadFile(there); err != nil || string(got) != "the person's own\n" {
		t.Errorf("the file that was there holds %q, %v", got, err)
	}
	folderHolds(t, filepath.Dir(file), filepath.Base(file), filepath.Base(there))
	p.leavesNoCopy(t)
}

func TestADecryptThatFailsLeavesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		file func(t *testing.T, p snapshotProject) []byte
		says []string
	}{
		"without the right key": {func(t *testing.T, p snapshotProject) []byte {
			file := p.encrypted(t, p.snapshot(t, 500))
			p.useKey(t, classicAdmin(t))
			return file
		}, []string{"key"}},
		"a changed byte": {func(t *testing.T, p snapshotProject) []byte {
			file := p.encrypted(t, p.snapshot(t, 500))
			return flipped(file, len(file)-1000)
		}, wordsForDamage},
		"cut short": {func(t *testing.T, p snapshotProject) []byte {
			file := p.encrypted(t, p.snapshot(t, 500))
			return file[:len(file)*2/3]
		}, wordsForDamage},
		"damaged before it was encrypted": {func(t *testing.T, p snapshotProject) []byte {
			snapshot := p.snapshot(t, 500)
			return p.encrypted(t, flipped(snapshot, len(snapshot)/2))
		}, wordsForDamage},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSnapshotProject(t)
			raw := c.file(t, p)
			file := place(t, scheduled+".snap.zst.age", raw)
			said, err := p.command(t, "decrypt", file)
			if err == nil {
				t.Errorf("decrypt succeeded:\n%s", said)
			}
			saysOneOf(t, said, c.says...)
			folderHolds(t, filepath.Dir(file), filepath.Base(file))
			if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, raw) {
				t.Errorf("the encrypted file changed: %v", err)
			}
			p.leavesNoCopy(t)
		})
	}
}

// Scenario 6: the right one.

func TestVerifyShowsWhatAWholeSnapshotOfThisClusterIs(t *testing.T) {
	for name, c := range map[string]struct {
		file      string
		encrypted bool
		when      string
	}{
		"encrypted":                  {scheduled + ".snap.zst.age", true, "2026-12-30"},
		"plain":                      {scheduled + ".snap", false, "2026-12-30"},
		"encrypted, no time in name": {"before-the-move.snap.zst.age", true, "unknown"},
		"plain, no time in name":     {"etcd.snapshot", false, "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSnapshotProject(t)
			p.allPlanes(t, "gone")
			raw := p.snapshot(t, 4711)
			if c.encrypted {
				raw = p.encrypted(t, raw)
			}
			file := place(t, c.file, raw)
			said, err := p.command(t, "verify", "small", file)
			if err != nil {
				t.Fatal(said)
			}
			contains(t, said, "small", "4711", c.when)
			if calls := p.calls(t); calls != "" {
				t.Errorf("it asked a node:\n%s", calls)
			}
			folderHolds(t, filepath.Dir(file), filepath.Base(file))
			p.leavesNoCopy(t)
		})
	}
}

// refused holds that verify fails on the file, and returns what it says.
func (p snapshotProject) refused(t *testing.T, file string) string {
	t.Helper()
	said, err := p.command(t, "verify", "small", file)
	if err == nil {
		t.Errorf("verify took it:\n%s", said)
	}
	return said
}

// Scenario 7: a damaged one.

func TestVerifyRefusesASnapshotThatIsNotWhole(t *testing.T) {
	inSecret := func(raw []byte) int { return bytes.LastIndex(raw, []byte(secretPrefix)) + len(secretPrefix) + 40 }
	for name, damage := range map[string]func(raw []byte) []byte{
		"cut in half":                    func(raw []byte) []byte { return raw[:len(raw)/2+100] },
		"cut by a few bytes":             func(raw []byte) []byte { return raw[:len(raw)-10] },
		"cut to nothing":                 func([]byte) []byte { return nil },
		"a changed byte in the middle":   func(raw []byte) []byte { return flipped(raw, len(raw)/2) },
		"a changed byte in the Secret":   func(raw []byte) []byte { return flipped(raw, inSecret(raw)) },
		"a changed byte in the checksum": func(raw []byte) []byte { return flipped(raw, len(raw)-1) },
	} {
		t.Run(name+", plain", func(t *testing.T) {
			p := newSnapshotProject(t)
			saysOneOf(t, p.refused(t, place(t, scheduled+".snap", damage(p.snapshot(t, 500)))), wordsForDamage...)
		})
		t.Run(name+", before it was encrypted", func(t *testing.T) {
			p := newSnapshotProject(t)
			saysOneOf(t, p.refused(t, place(t, scheduled+".snap.zst.age", p.encrypted(t, damage(p.snapshot(t, 500))))), wordsForDamage...)
		})
	}
	for name, damage := range map[string]func(raw []byte) []byte{
		"cut in half":    func(raw []byte) []byte { return raw[:len(raw)/2] },
		"a changed byte": func(raw []byte) []byte { return flipped(raw, len(raw)-1000) },
	} {
		t.Run(name+", after it was encrypted", func(t *testing.T) {
			p := newSnapshotProject(t)
			saysOneOf(t, p.refused(t, place(t, scheduled+".snap.zst.age", damage(p.encrypted(t, p.snapshot(t, 500))))), wordsForDamage...)
		})
	}
}

// Scenario 8: another cluster's.

func TestVerifyRefusesAnotherClustersSnapshotAndSaysWhose(t *testing.T) {
	p := newSnapshotProject(t)
	raw := etcdSnapshot(t, etcdState{cluster: "harbour", id: "42", key: randomBytes(t, 32), revision: 500})
	said := p.refused(t, place(t, scheduled+".snap", raw))
	contains(t, said, "harbour", "42")
}

func TestVerifyRefusesTheSnapshotOfAnotherClusterWithTheSameNameAndID(t *testing.T) {
	p := newSnapshotProject(t)
	raw := etcdSnapshot(t, etcdState{cluster: "small", id: "1", key: randomBytes(t, 32), revision: 500})
	said := p.refused(t, place(t, scheduled+".snap", raw))
	contains(t, said, "small")
	saysOneOf(t, said, "another", "other cluster", "different", "not this cluster", "encryption key")
}

// Scenario 9: it can't tell.

func TestVerifyRefusesASnapshotWithoutASecretToTry(t *testing.T) {
	for name, state := range map[string]etcdState{
		"no Secret":                     {cluster: "small", id: "1", revision: 500},
		"a Secret that isn't encrypted": {cluster: "small", id: "1", plainSecret: true, revision: 500},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSnapshotProject(t)
			contains(t, p.refused(t, place(t, scheduled+".snap", etcdSnapshot(t, state))), "Secret")
		})
	}
}

func TestVerifyRefusesAnEmptyPath(t *testing.T) {
	p := newSnapshotProject(t)
	said := p.refused(t, "")
	saysOneOf(t, said, "empty", "no file given", "no path", "missing file", "name the file", "give the file")
	if mentions(said, "no such file") {
		t.Errorf("it takes the empty path for a missing file:\n%s", said)
	}
}

func TestVerifyRefusesAMissingFile(t *testing.T) {
	p := newSnapshotProject(t)
	file := filepath.Join(p.here, scheduled+".snap")
	said := p.refused(t, file)
	contains(t, said, filepath.Base(file))
	saysOneOf(t, said, "no such file", "not exist", "not there", "no file", "not found")
}

func TestVerifyRefusesACopyOfEtcdsOwnDatabase(t *testing.T) {
	p := newSnapshotProject(t)
	whole := p.snapshot(t, 500)
	contains(t, p.refused(t, place(t, "db", whole[:len(whole)-sha256.Size])), "database")
}
