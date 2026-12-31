// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v4"
	"golang.org/x/mod/semver"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

// generatedCases is how many folders the test makes, one for each seed below it.
const generatedCases = 100

// The ways an adopter's copy of a file differs from the one a release shipped.
var variations = []string{"dotted or inline settings", "a comment on a line", "a comment beside a value", "a label", "a second document", "CRLF", "no last newline", "a removed key"}

// baseFolder is a project's folder, and for each file an adopter may have changed, the lines an update of it keeps.
type baseFolder struct {
	root  string
	files []string
	kept  map[string]map[string]bool
}

func TestTheStepsKeepWhatAnAdopterChanged(t *testing.T) {
	t.Parallel()
	bases := []baseFolder{newBaseFolder(t, lgtmFolder(t)), newBaseFolder(t, v010Repo(t, "REPO_URL: https://github.com/o/p", "REPO_SYNC_URL: ssh://git@github.com/o/p"))}
	for seed := range generatedCases {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(uint64(seed), 0))
			base := bases[r.IntN(len(bases))]
			root := copyFolder(t, base.root)
			// The first variation goes round, so that each is tried; up to two more come at random.
			picked := []int{seed % len(variations)}
			for range r.IntN(3) {
				picked = append(picked, r.IntN(len(variations)))
			}
			// The settings are rewritten first, as the first variation in the list: the others work on what that left.
			slices.Sort(picked)
			var made []string
			marks := map[string]string{}
			for i, v := range picked {
				mark := fmt.Sprintf("adopter-%d-%d", seed, i)
				file, marked := vary(t, r, root, base, variations[v], mark)
				if file == "" {
					continue
				}
				made = append(made, variations[v]+" in "+file)
				if marked {
					marks[mark] = file
				}
			}
			if len(made) == 0 {
				t.Fatalf("no variation of %v applies", picked)
			}
			fail := func(format string, args ...any) {
				t.Helper()
				t.Errorf("seed %d, %s: %s", seed, strings.Join(made, ", "), fmt.Sprintf(format, args...))
			}

			said, err := applySteps(root, false)
			var unsettled []string
			if stop := (*update.Stop)(nil); errors.As(err, &stop) {
				for _, f := range stop.Files {
					unsettled = append(unsettled, f.File)
				}
			}
			if err != nil {
				refusal := err.Error() + "\n" + strings.Join(unsettled, "\n")
				if !slices.ContainsFunc(slices.Collect(maps.Keys(folderText(t, root))), func(f string) bool { return strings.Contains(refusal, f) }) {
					fail("failed and named no file: %v", err)
				}
			}
			after := folderText(t, root)
			for file, text := range after {
				if !slices.Contains(unsettled, file) {
					if err := parses(file, text); err != nil {
						fail("%s does not parse: %v", file, err)
					}
				}
			}
			for mark, file := range marks {
				// Only the notice that repo-vars.yaml was written anew excuses a loss.
				rewritten := file == repoVarsPath && strings.Contains(said, "wrote "+repoVarsPath+" anew ")
				if !strings.Contains(after[file], mark) && !rewritten {
					fail("lost %q of %s", mark, file)
				}
			}
			if err != nil {
				return
			}
			if _, err := applySteps(root, true); err != nil {
				fail("the second run failed: %v", err)
			}
			again := folderText(t, root)
			for file, text := range after {
				if now, ok := again[file]; !ok || now != text {
					fail("the second run changed or removed %s", file)
				}
			}
			for file := range again {
				if _, ok := after[file]; !ok {
					fail("the second run added %s", file)
				}
			}
		})
	}
}

// lgtmFolder is a project whose cluster runs LGTM, with each file a step merges as v0.0.1 ships it.
func lgtmFolder(t *testing.T) string {
	t.Helper()
	root := newProject(t, pinned, "a")
	addLGTM(t, root, "a")
	for _, snapshot := range update.Registered() {
		for _, step := range snapshot.Steps {
			if m, ok := step.(update.Merge); ok && m.Bases["v0.0.1"] != "" && strings.Contains(m.Path, "<cluster>") {
				write(t, root, strings.Replace(m.Path, "<cluster>", "a", 1), m.Bases["v0.0.1"])
			}
		}
	}
	return root
}

// applySteps applies every registered step but HostsAddress, which needs git, release by release, and returns what they
// said. A second run leaves out the merges too: an update takes a release's merge once.
func applySteps(root string, second bool) (string, error) {
	var out bytes.Buffer
	from := "v0.0.2"
	for _, version := range slices.SortedFunc(maps.Keys(update.Registered()), semver.Compare) {
		for _, step := range update.Registered()[version].Steps {
			_, merge := step.(update.Merge)
			if _, ok := step.(update.HostsAddress); ok || merge && second {
				continue
			}
			if _, err := step.Apply(update.Env{Root: root, From: from, Version: version, Digests: &fakeDigests{}, Out: &out}); err != nil {
				return out.String(), fmt.Errorf("%s %T: %w", version, step, err)
			}
		}
		from = version
	}
	return out.String(), nil
}

// newBaseFolder takes root's git folder away, and notes what an update of an untouched copy keeps.
func newBaseFolder(t *testing.T, root string) baseFolder {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	updated := copyFolder(t, root)
	if _, err := applySteps(updated, false); err != nil {
		t.Fatal(err)
	}
	before, after := folderText(t, root), folderText(t, updated)
	base := baseFolder{root: root, kept: map[string]map[string]bool{}}
	for file, text := range before {
		// A generated file is the CLI's to write anew, and one no step changes has nothing to lose.
		if strings.Contains(text, "Don't edit") || text == after[file] && file != "mise.toml" {
			continue
		}
		base.files = append(base.files, file)
		base.kept[file] = map[string]bool{}
		for line := range strings.Lines(after[file]) {
			base.kept[file][line] = true
		}
	}
	slices.Sort(base.files)
	return base
}

func copyFolder(t *testing.T, from string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	return root
}

// folderText is the text of every YAML and TOML file under root, by its path.
func folderText(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains([]string{".yaml", ".yml", ".toml"}, filepath.Ext(path)) {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(root, path))
		out[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func parses(file, text string) error {
	if strings.HasSuffix(file, ".toml") {
		return toml.Unmarshal([]byte(text), &map[string]any{})
	}
	for dec := yaml.NewDecoder(strings.NewReader(text)); ; {
		var doc any
		if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
	}
}

// vary changes one of the base's files under root, and returns it, and whether the mark is now in it; "" when no file takes the variation.
func vary(t *testing.T, r *rand.Rand, root string, base baseFolder, variation, mark string) (string, bool) {
	t.Helper()
	files := base.files
	if variation == "dotted or inline settings" {
		files = []string{"mise.toml"}
	}
	for _, i := range r.Perm(len(files)) {
		file := files[i]
		text := read(t, root, file)
		lines := slices.Collect(strings.Lines(text))
		// kept are the lines the update of the untouched folder keeps: a comment on a line it removes goes with the line.
		var kept []int
		for n, line := range lines {
			if strings.TrimSpace(line) != "" && base.kept[file][line] {
				kept = append(kept, n)
			}
		}
		out, marked := text, false
		switch variation {
		case "a comment on a line", "a comment beside a value", "a removed key":
			for _, n := range r.Perm(len(kept)) {
				changed, line := slices.Clone(lines), lines[kept[n]]
				switch variation {
				case "a comment on a line":
					changed[kept[n]] = line[:len(line)-len(strings.TrimLeft(line, " "))] + "# " + mark + "\n" + line
				case "a comment beside a value":
					changed[kept[n]] = strings.TrimSuffix(line, "\n") + " # " + mark + "\n"
				default:
					if !strings.Contains(line, ": ") && !strings.Contains(line, " = ") {
						continue
					}
					changed[kept[n]] = ""
				}
				if candidate := strings.Join(changed, ""); parses(file, candidate) == nil {
					out, marked = candidate, variation != "a removed key"
					break
				}
			}
		case "a label":
			out, marked = strings.Replace(text, "\nmetadata:\n", "\nmetadata:\n  labels:\n    team: "+mark+"\n", 1), true
		case "a second document":
			if strings.HasPrefix(file, "kubernetes/") {
				out, marked = text+"---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: "+mark+"\n", true
			}
		case "CRLF":
			out = strings.ReplaceAll(text, "\n", "\r\n")
		case "no last newline":
			out = strings.TrimRight(text, "\n")
		case "dotted or inline settings":
			out, marked = withoutSettingsHeader(text, r.IntN(2) == 0, mark), true
		}
		if out == text || parses(file, out) != nil {
			continue
		}
		write(t, root, file, out)
		return file, marked
	}
	return "", false
}

// withoutSettingsHeader writes mise.toml's [settings] as dotted keys or an inline table, as a project from before v0.1.0 may, with a setting of the adopter's own.
func withoutSettingsHeader(text string, inline bool, mark string) string {
	before, rest, ok := strings.Cut(text, "[settings]\n")
	if !ok {
		return text
	}
	section, after, _ := strings.Cut(rest, "\n\n")
	keys := []string{`env_file = "` + mark + `"`}
	for line := range strings.Lines(section) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "minimum_release_age_excludes") {
			keys = append(keys, line)
		}
	}
	settings := "settings = { " + strings.Join(keys, ", ") + " }\n"
	if !inline {
		settings = "settings." + strings.Join(keys, "\nsettings.") + "\n"
	}
	return settings + before + after
}
