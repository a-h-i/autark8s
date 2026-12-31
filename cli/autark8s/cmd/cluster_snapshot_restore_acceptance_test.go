// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.etcd.io/etcd/server/v3/storage/mvcc"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

// shortWaits, when a test file of the command sets it, shortens for one test how long restore waits for a node and for etcd.
var shortWaits func(t *testing.T)

// newRestoreProject is a project whose control planes all run and wait for a bootstrap.
func newRestoreProject(t *testing.T) snapshotProject {
	t.Helper()
	p := newSnapshotProject(t)
	p.allPlanes(t, "waits")
	return p
}

// goodFile is an encrypted snapshot of small at revision 500.
func (p snapshotProject) goodFile(t *testing.T) string {
	t.Helper()
	return place(t, scheduled+".snap.zst.age", p.encrypted(t, p.snapshot(t, 500)))
}

// restore runs restore with --apply, where nobody can answer a question.
func (p snapshotProject) restore(t *testing.T, file string, args ...string) (said string, err error) {
	t.Helper()
	return p.command(t, append([]string{"restore", "small", file, "--apply"}, args...)...)
}

// whenAsked is a terminal where something happens while the person reads the question, before they answer yes.
type whenAsked struct {
	happens func()
	answer  *strings.Reader
}

func (w whenAsked) Read(into []byte) (int, error) {
	if w.answer.Len() == 2 {
		w.happens()
	}
	return w.answer.Read(into)
}

func saysYesAfter(happens func()) io.Reader {
	return interact.AsTerminal(whenAsked{happens, strings.NewReader("y\n")})
}

var changesANode = regexp.MustCompile(`(?m)^talosctl .*\b(bootstrap|reset|restart|stop|reboot|shutdown|upgrade|apply-config|patch|edit|remove-member|leave|forfeit-leadership)\b.*$`)

// submittedTo holds that the only changes sent to nodes are one recovery to each of the named control planes, in their order.
func (p snapshotProject) submittedTo(t *testing.T, names ...string) {
	t.Helper()
	calls := changesANode.FindAllString(p.calls(t), -1)
	for _, call := range calls {
		if !strings.Contains(call, "--recover-from") || strings.Contains(call, "skip-hash-check") {
			t.Errorf("it is not a recovery that checks the hash: %s", call)
		}
	}
	want := ""
	for _, name := range names {
		want += planeIP[name] + "\n"
	}
	reached, err := os.ReadFile(filepath.Join(p.answers, "bootstrapped"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if len(calls) != len(names) || string(reached) != want {
		t.Errorf("it sent\n%s\nto\n%s\nwant one recovery to each of %q", strings.Join(calls, "\n"), reached, names)
	}
}

// refuses holds that restore failed, sent no node anything, left no copy, and says each of the words.
func (p snapshotProject) refuses(t *testing.T, said string, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("restore succeeded:\n%s", said)
	}
	p.submittedTo(t)
	p.leavesNoCopy(t)
	contains(t, said, words...)
}

// Scenario 2: the same file again.

func TestEachRestoreOfAFileEndsAboveEveryEarlierRevisionAndLeavesTheFile(t *testing.T) {
	p := newRestoreProject(t)
	file := p.goodFile(t)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, clock := range []time.Time{time.Date(2027, 1, 2, 3, 4, 5, 678e6, time.UTC), time.Date(2027, 1, 2, 3, 24, 5, 678e6, time.UTC)} {
		p.allPlanes(t, "waits")
		p.clock(t, clock)
		if said, err := p.restore(t, file); err != nil {
			t.Fatal(said)
		}
		sent, err := os.ReadFile(filepath.Join(p.answers, "sent"))
		if err != nil {
			t.Fatal(err)
		}
		_, path, err := etcdRestores(t, sent)
		if err != nil {
			t.Fatalf("etcd refuses what was sent: %v", err)
		}
		database, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		store := etcdOf(t, database)
		if got := store.Rev(); got != clock.UnixMilli() {
			t.Errorf("etcd starts at revision %d, want the node's time, %d", got, clock.UnixMilli())
		}
		if _, err := store.Range(t.Context(), []byte(secretKey), nil, mvcc.RangeOptions{Rev: clock.UnixMilli() - 1}); !errors.Is(err, mvcc.ErrCompacted) {
			t.Errorf("a client that reads on from an earlier revision gets %v, want that it is compacted", err)
		}
		if stored := storedSecret(t, store); !bytes.HasPrefix(stored, []byte(secretPrefix)) {
			t.Errorf("the Secret is now %q", stored)
		}
		folder, err := os.ReadFile(filepath.Join(p.answers, "folder"))
		if err != nil || !strings.HasPrefix(string(folder), "drwx------") {
			t.Errorf("the copy that was sent was in a folder others can read: %s, %v", folder, err)
		}
	}
	p.submittedTo(t, "small-cp-1", "small-cp-1")
	folderHolds(t, filepath.Dir(file), filepath.Base(file))
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, before) {
		t.Errorf("the file changed: %v", err)
	}
	p.leavesNoCopy(t)
}

// Scenario 3: which control plane.

func TestRestoreRecoversOneControlPlaneAndSaysWhich(t *testing.T) {
	for name, c := range map[string]struct {
		gone []string
		args []string
		want string
	}{
		"the first by name when all wait": {nil, nil, "small-cp-1"},
		"the only one that waits":         {[]string{"small-cp-1", "small-cp-3"}, []string{"--gone", "small-cp-1", "--gone", "small-cp-3"}, "small-cp-2"},
		"the one named":                   {nil, []string{"--node", "small-cp-3"}, "small-cp-3"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newRestoreProject(t)
			for _, plane := range c.gone {
				p.plane(t, plane, "gone")
			}
			said, err := p.restore(t, p.goodFile(t), c.args...)
			if err != nil {
				t.Fatal(said)
			}
			contains(t, said, c.want)
			p.submittedTo(t, c.want)
		})
	}
}

// Scenario 4: a file that verify refuses.

func TestRestoreAsksNoNodeAboutAFileThatVerifyRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		file func(t *testing.T, p snapshotProject) string
		says []string
	}{
		"damaged": {func(t *testing.T, p snapshotProject) string {
			raw := p.snapshot(t, 500)
			return place(t, scheduled+".snap", flipped(raw, len(raw)/2))
		}, wordsForDamage},
		"another cluster's": {func(t *testing.T, _ snapshotProject) string {
			return place(t, scheduled+".snap", etcdSnapshot(t, etcdState{cluster: "harbour", id: "42", key: randomBytes(t, 32), revision: 500}))
		}, []string{"harbour"}},
		"not to be told": {func(t *testing.T, _ snapshotProject) string {
			return place(t, scheduled+".snap", etcdSnapshot(t, etcdState{cluster: "small", id: "1", revision: 500}))
		}, []string{"Secret"}},
		"missing":       {func(_ *testing.T, p snapshotProject) string { return filepath.Join(p.here, scheduled+".snap") }, []string{scheduled + ".snap"}},
		"an empty path": {func(*testing.T, snapshotProject) string { return "" }, []string{"empty", "no file given", "no path", "name the file", "give the file"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newRestoreProject(t)
			said, err := p.restore(t, c.file(t, p))
			p.refuses(t, said, err)
			saysOneOf(t, said, c.says...)
			if calls := p.calls(t); calls != "" {
				t.Errorf("it asked a node:\n%s", calls)
			}
		})
	}
}

// Scenario 5: an etcd with data.

func TestRestoreRefusesBesideAnEtcdWithData(t *testing.T) {
	for _, state := range []string{"healthy", "no-leader", "crashing"} {
		t.Run(state, func(t *testing.T) {
			p := newRestoreProject(t)
			file := p.goodFile(t)
			for _, plane := range []string{"small-cp-1", "small-cp-3"} {
				for _, args := range [][]string{nil, {"--gone", plane}, {"--node", plane}} {
					p.allPlanes(t, "waits")
					p.plane(t, plane, state)
					said, err := p.restore(t, file, args...)
					p.refuses(t, said, err, plane)
				}
			}
		})
	}
}

// Scenario 6: a control plane that doesn't answer.

func TestRestoreRefusesBesideAControlPlaneThatDoesNotAnswer(t *testing.T) {
	for _, state := range []string{"gone", "silent"} {
		t.Run(state, func(t *testing.T) {
			p := newRestoreProject(t)
			if shortWaits != nil {
				shortWaits(t)
			}
			p.plane(t, "small-cp-2", state)
			said, err := p.restore(t, p.goodFile(t))
			p.refuses(t, said, err, "small-cp-2")
		})
	}
}

func TestRestoreBesideAControlPlaneNamedAsGoneWarnsOfASecondCluster(t *testing.T) {
	p := newRestoreProject(t)
	p.plane(t, "small-cp-2", "gone")
	restore := []string{"restore", "small", p.goodFile(t), "--gone", "small-cp-2"}
	said, _ := p.answered(t.Context(), t, interact.AsTerminal(strings.NewReader("n\n")), restore...)
	contains(t, said, "small-cp-2", "second cluster")
	p.submittedTo(t)
	if said, err := p.answered(t.Context(), t, interact.AsTerminal(strings.NewReader("y\n")), restore...); err != nil {
		t.Fatal(said)
	}
	p.submittedTo(t, "small-cp-1")
}

func TestOneGoneControlPlaneDoesNotExcuseAnother(t *testing.T) {
	p := newRestoreProject(t)
	p.plane(t, "small-cp-2", "gone")
	p.plane(t, "small-cp-3", "gone")
	said, err := p.restore(t, p.goodFile(t), "--gone", "small-cp-2")
	p.refuses(t, said, err, "small-cp-3")
}

// Scenario 7: not ready yet.

func TestRestoreSaysToWaitForANodeThatInstallsOrStarts(t *testing.T) {
	for _, state := range []string{"installing", "starting", "preparing"} {
		t.Run(state, func(t *testing.T) {
			p := newRestoreProject(t)
			file := p.goodFile(t)
			for _, plane := range []string{"small-cp-1", "small-cp-3"} {
				p.allPlanes(t, "waits")
				p.plane(t, plane, state)
				said, err := p.restore(t, file)
				p.refuses(t, said, err, plane, "wait")
			}
		})
	}
}

func TestRestoreOnTalos114NamesThePageWithTheStepsByHand(t *testing.T) {
	p := newRestoreProject(t)
	topology := filepath.Join(p.root, "topology/clusters/small.yaml")
	raw, err := os.ReadFile(topology)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, topology, strings.Replace(string(raw), "talos_version: v1.15.0", "talos_version: v1.14.9", 1))
	p.allPlanes(t, "talos-1.14")
	said, err := p.restore(t, p.goodFile(t))
	p.refuses(t, said, err, "1.14")
	saysOneOf(t, said, "start-etcd-from-a-snapshot", "starting etcd from a snapshot")
}

// Scenario 8: it changed while the person read the question.

func TestRestoreRefusesWhenAControlPlaneChangedBeforeTheYes(t *testing.T) {
	for _, plane := range []string{"small-cp-1", "small-cp-3"} {
		for _, state := range []string{"healthy", "crashing", "gone"} {
			t.Run(plane+" is "+state, func(t *testing.T) {
				p := newRestoreProject(t)
				asked := false
				in := saysYesAfter(func() { asked = true; p.plane(t, plane, state) })
				said, err := p.answered(t.Context(), t, in, "restore", "small", p.goodFile(t))
				if !asked {
					t.Errorf("it did not ask:\n%s", said)
				}
				p.refuses(t, said, err, plane)
			})
		}
	}
}

// Scenario 9: a wrong clock.

func TestRestoreRefusesANodeWhoseTimeIsNotAfterTheSnapshots(t *testing.T) {
	p := newRestoreProject(t)
	p.clock(t, time.UnixMilli(400))
	said, err := p.restore(t, p.goodFile(t))
	p.refuses(t, said, err, "small-cp-1")
	saysOneOf(t, said, "clock", "time")
}

// Scenario 10: etcd refused the file.

func TestAFileThatEtcdRefusesFailsAndTheNextGoodOneDoesNotShowItsReason(t *testing.T) {
	p := newRestoreProject(t)
	file := p.goodFile(t)
	p.recovers(t, "refused")
	said, err := p.restore(t, file)
	if err == nil {
		t.Errorf("restore succeeded:\n%s", said)
	}
	contains(t, said, "expected sha256 [1 2 3], got [4 5 6]", "small-cp-1", "wait")
	p.submittedTo(t, "small-cp-1")
	p.leavesNoCopy(t)

	p.recovers(t, "healthy")
	said, err = p.restore(t, file)
	if err != nil || strings.Contains(said, "expected sha256") {
		t.Errorf("a good file after it: %v\n%s", err, said)
	}
	p.submittedTo(t, "small-cp-1", "small-cp-1")
}

// Scenario 11: nobody knows.

func TestAnOutcomeThatNobodyKnowsIsSaidToBeUnknown(t *testing.T) {
	for name, outcome := range map[string]string{"the connection is lost": "lost", "etcd does not start": "crashing"} {
		t.Run(name, func(t *testing.T) {
			p := newRestoreProject(t)
			if shortWaits != nil {
				shortWaits(t)
			}
			p.recovers(t, outcome)
			said, err := p.restore(t, p.goodFile(t))
			if err == nil {
				t.Errorf("restore succeeded:\n%s", said)
			}
			contains(t, said, "unknown", "wipe", "talosctl")
			saysOneOf(t, said, "don't", "do not", "never")
			saysOneOf(t, said, "get etcdmembershipstatus", "service etcd")
			p.submittedTo(t, "small-cp-1")
			p.leavesNoCopy(t)
		})
	}
}

// Scenario 12: no, or an interrupt.

func TestANoAfterReadingWhatIsLostChangesNothing(t *testing.T) {
	p := newRestoreProject(t)
	said, _ := p.answered(t.Context(), t, interact.AsTerminal(strings.NewReader("n\n")), "restore", "small", p.goodFile(t))
	contains(t, said, "small-cp-1", scheduled)
	saysOneOf(t, said, "lost", "lose", "losing")
	p.submittedTo(t)
	p.leavesNoCopy(t)
}

func TestAnInterruptAtTheQuestionChangesNothing(t *testing.T) {
	p := newRestoreProject(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said, err := p.answered(ctx, t, interact.AsTerminal(interrupting{t, cancel}), "restore", "small", p.goodFile(t))
	if ctx.Err() == nil {
		t.Errorf("it did not ask:\n%s", said)
	}
	p.refuses(t, said, err)
}

func TestWithoutATerminalOrApplyRestoreChangesNothing(t *testing.T) {
	p := newRestoreProject(t)
	said, _ := p.command(t, "restore", "small", p.goodFile(t))
	contains(t, said, "--apply")
	p.submittedTo(t)
	p.leavesNoCopy(t)
}

func TestARestoreThatIsStoppedLeavesNoCopyOfTheSnapshot(t *testing.T) {
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(signal.String(), func(t *testing.T) {
			builtCLI(t)
			p := newRestoreProject(t)
			p.recovers(t, "hangs")
			here, _ := p.interrupted(t, signal, filepath.Join(p.answers, "hanging"), "restore", "small", p.goodFile(t), "--apply")
			folderHolds(t, here)
			p.leavesNoCopy(t)
		})
	}
}
