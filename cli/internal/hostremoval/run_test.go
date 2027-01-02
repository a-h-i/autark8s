// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filesUnder is the text of every file under root, by its path in it.
func filesUnder(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(os.DirFS(root), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(root, rel))
		files[rel] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// dropsAll is the plan that removes atlas with every VM on it, whose clusters were never built.
func dropsAll(t *testing.T) (Plan, string) {
	t.Helper()
	seen, root := seenOfAtlas(t)
	plan, err := seen.Decide([]Choice{dropOf("ci", "cp-1"), dropOf("ci", "worker-1"), dropOf("obs", "worker-1")})
	if err != nil {
		t.Fatal(err)
	}
	return plan, root
}

func TestTheHostsOwnFilesGoLast(t *testing.T) {
	t.Parallel()
	const secrets = "ansible/inventory/host_vars/atlas.sops.yaml"
	for name, c := range map[string]struct {
		withSecrets bool
		want        string
	}{
		"with a secrets file":    {true, "deleted " + secrets + "\ndeleted topology/hosts/atlas.yaml\n"},
		"without a secrets file": {false, "deleted topology/hosts/atlas.yaml\n"},
	} {
		plan, root := dropsAll(t)
		plan.secrets = c.withSecrets
		if c.withSecrets {
			if err := os.MkdirAll(filepath.Join(root, filepath.Dir(secrets)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, secrets), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var out bytes.Buffer
		if err := plan.Run(context.Background(), root, &out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := "changed topology/clusters/ci.yaml\nchanged topology/clusters/obs.yaml\n" + c.want; out.String() != want {
			t.Errorf("%s: printed\n%swant\n%s", name, out.String(), want)
		}
		files := filesUnder(t, root)
		if len(files) != 4 {
			t.Errorf("%s: %d files are left, want two clusters' and two hosts'", name, len(files))
		}
		for _, cluster := range []string{"ci", "obs"} {
			if text := files["topology/clusters/"+cluster+".yaml"]; text == "" || strings.Contains(text, "atlas") {
				t.Errorf("%s: the file of %s is\n%s", name, cluster, text)
			}
		}
	}
}

func TestAFileChangedSinceItWasReadStopsTheRemovalBeforeItsFirstStep(t *testing.T) {
	t.Parallel()
	for _, changed := range []string{"topology/clusters/obs.yaml", "topology/hosts/atlas.yaml", "ansible/inventory/host_vars/atlas.sops.yaml"} {
		plan, root := dropsAll(t)
		path := filepath.Join(root, changed)
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, "# edited\n"...), 0o644); err != nil {
			t.Fatal(err)
		}
		before := filesUnder(t, root)
		var out bytes.Buffer
		if err := plan.Run(context.Background(), root, &out); err == nil || !strings.Contains(err.Error(), changed) {
			t.Errorf("%s: got %v", changed, err)
		}
		after := filesUnder(t, root)
		if len(after) != len(before) || out.Len() > 0 {
			t.Errorf("%s: %d of %d files are left, printed %q", changed, len(after), len(before), out.String())
		}
		for file, text := range before {
			if after[file] != text {
				t.Errorf("%s: %s was changed", changed, file)
			}
		}
	}
}

func TestAnInterruptedRemovalSaysHowToFinishIt(t *testing.T) {
	t.Parallel()
	plan, root := dropsAll(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	want := "context canceled\natlas is not removed yet: run the same command again, and it finishes"
	if err := plan.Run(ctx, root, &bytes.Buffer{}); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if text := filesUnder(t, root)["topology/clusters/ci.yaml"]; !strings.Contains(text, "atlas") {
		t.Error("a step was made after the interruption")
	}
}

// A change of one of two linked files would be a change of the other.
func TestTwoFilesOfTheRemovalThatAreOneAreRefused(t *testing.T) {
	t.Parallel()
	_, root := seenOfAtlas(t)
	if err := checkLinks(root, []string{"ci", "obs"}, "atlas"); err != nil {
		t.Errorf("files of their own: %v", err)
	}
	ci := filepath.Join(root, "topology/clusters/ci.yaml")
	if err := errors.Join(os.Remove(ci), os.Symlink("obs.yaml", ci)); err != nil {
		t.Fatal(err)
	}
	want := "topology/clusters/ci.yaml and topology/clusters/obs.yaml are the same file: make them two files, then run the command again; nothing was changed"
	if err := checkLinks(root, []string{"ci", "obs"}, "atlas"); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}
