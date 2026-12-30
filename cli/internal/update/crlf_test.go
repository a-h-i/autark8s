// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func toCRLF(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }

// saidLF is the line an update prints for a file it wrote that had CRLF.
func saidLF(file string) string { return "wrote " + file + " with LF line ends: it had CRLF\n" }

func TestAStepChangesAFileWithCRLFAsItDoesOneWithLF(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, text, want string
		step             update.Step
	}{
		"a comment": {
			"a.yaml", "# one\nx: 1\n", "# one\n# two\nx: 1\n",
			update.AddComment{Path: "a.yaml", After: "# one", Comment: "# two"},
		},
		"a text over two lines": {
			"a.yaml", "# old\nx: 1\n", "# new\n# more\nx: 1\n",
			update.RenameText{Path: "a.yaml", Pairs: [][2]string{{"# old\nx", "# new\n# more\nx"}}},
		},
		"a setting": {
			"mise.toml", "[settings]\njobs = 4\n", "[settings]\njobs = 4\n# c\nk = true\n",
			update.MiseSetting{Key: "k", Value: "true", Comment: "# c"},
		},
		"a merge": {
			"values.yaml", "# The values.\n# Two.\nreplicas: 2\nport: 80\nimage: busybox:1.36\n", "# The values.\n# Two.\nreplicas: 2\nport: 80\nimage: busybox:1.37\n",
			valuesMerge("values.yaml"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, text := range []string{c.text, toCRLF(c.text)} {
				root := t.TempDir()
				write(t, root, c.file, text)
				changed, err := c.step.Apply(update.Env{Root: root, From: pinned, Version: "v0.0.3", Out: io.Discard})
				if err != nil || !slices.Equal(changed, []string{c.file}) {
					t.Errorf("from %q: changed %v, %v", text, changed, err)
				}
				if got := read(t, root, c.file); got != c.want {
					t.Errorf("from %q:\n%q\nwant:\n%q", text, got, c.want)
				}
			}
		})
	}
}

func TestAnUpdateOfAProjectWithCRLFWritesWhatItWritesWithLFAndSaysSoOnceForEachFile(t *testing.T) {
	t.Parallel()
	lf := newProject(t, "v0.1.1", "a")
	crlf := copyFolder(t, lf)
	before := map[string]string{}
	for file, text := range folderText(t, crlf) {
		if strings.Contains(file, ".sops.") || strings.HasSuffix(file, ".lock") || !strings.Contains(text, "\n") {
			continue
		}
		before[file] = toCRLF(text)
		write(t, crlf, file, before[file])
	}
	git(t, crlf, "commit", "-qam", "CRLF")

	o := update.Options{Releases: releases("v0.1.1", "v0.2.0", "v0.2.1", "v0.2.2", "v0.2.3", "v0.2.4", "v0.3.0"), Snapshots: update.Registered(), Apply: true}
	if res, err := runUpdate(t, lf, o); err != nil {
		t.Fatalf("with LF: %v\n%s", err, res.out)
	}
	res, err := runUpdate(t, crlf, o)
	if err != nil {
		t.Fatalf("with CRLF: %v\n%s", err, res.out)
	}

	want, got := folderText(t, lf), folderText(t, crlf)
	written := 0
	for file, was := range before {
		now, there := got[file]
		said := strings.Count(res.out, saidLF(file))
		switch {
		case !there:
			if _, kept := want[file]; kept || said != 0 {
				t.Errorf("%s: gone, there with LF: %v, said %d times", file, kept, said)
			}
		case now == was:
			if toCRLF(want[file]) != was || said != 0 {
				t.Errorf("%s was not written, and is with LF; said %d times", file, said)
			}
		default:
			written++
			if said != 1 {
				t.Errorf("%s: said %d times, want once", file, said)
			}
			if now != want[file] {
				t.Errorf("%s:\n%q\nwant:\n%q", file, now, want[file])
			}
		}
	}
	if written == 0 || written == len(before) {
		t.Errorf("%d of %d files were written: the test needs both kinds", written, len(before))
	}
	for file := range want {
		if _, there := got[file]; !there {
			t.Errorf("%s is missing", file)
		}
	}
}

// rewriteOnContinue stops, and rewrites the file once the person continues.
type rewriteOnContinue struct{ update.RenameText }

func (s rewriteOnContinue) Apply(update.Env) ([]string, error) {
	return nil, &update.Stop{Files: []update.Unsettled{{File: s.Path, Why: "look at it"}}}
}

func (s rewriteOnContinue) Continue(env update.Env) ([]string, error) { return s.RenameText.Apply(env) }

func TestAContinuedUpdateSaysWhichFilesWithCRLFItWrote(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	commitFiles(t, root, map[string]string{"notes.txt": "old\r\n", "other.txt": "old\r\n"})
	step := rewriteOnContinue{update.RenameText{Path: "notes.txt", Pairs: [][2]string{{"old", "new"}}}}
	o := update.Options{Releases: releases(pinned, "v0.0.3"), Snapshots: update.Snapshots{"v0.0.3": {Steps: []update.Step{step}}}, Apply: true}
	if res, err := runUpdate(t, root, o); !errors.Is(err, update.ErrStopped) || strings.Contains(res.out, "CRLF") {
		t.Fatalf("%v\n%s", err, res.out)
	}
	res, err := runWith(t, root, o, update.Continue)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(res.out, saidLF("notes.txt")) != 1 || strings.Contains(res.out, "other.txt") {
		t.Errorf("said:\n%s", res.out)
	}
	if got := read(t, root, "notes.txt"); got != "new\n" {
		t.Errorf("notes.txt is %q", got)
	}
}

func TestAMergeThatChangesNothingLeavesTheFileAndItsLineEnds(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"# mine\n" + valuesTheirs, toCRLF("# mine\n" + valuesTheirs)} {
		root := t.TempDir()
		write(t, root, "values.yaml", text)
		changed, err := valuesMerge("values.yaml").Apply(update.Env{Root: root, From: pinned, Version: "v0.0.3", Out: io.Discard})
		if err != nil || len(changed) != 0 {
			t.Errorf("from %q: changed %v, %v", text, changed, err)
		}
		if got := read(t, root, "values.yaml"); got != text {
			t.Errorf("from %q: %q", text, got)
		}
	}
}
