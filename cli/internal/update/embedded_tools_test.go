// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

type miseConfig struct {
	Include []string
	Tools   map[string]any
}

func parseMise(t *testing.T, text string) miseConfig {
	t.Helper()
	var config miseConfig
	if err := toml.Unmarshal([]byte(text), &config); err != nil {
		t.Fatalf("%v in\n%s", err, text)
	}
	return config
}

// embeddedProject is a project on v0.2.0 whose mise.toml is head, the CLI's pin, then tail.
func embeddedProject(t *testing.T, head, tail string) string {
	t.Helper()
	root := newProject(t, "v0.1.1")
	write(t, root, "ansible/requirements.yml", strings.ReplaceAll(read(t, root, "ansible/requirements.yml"), "0.1.1", "0.2.0"))
	write(t, root, "mise.toml", head+"[tools.autark8s]\nversion = \"v0.2.0\"\n"+tail)
	git(t, root, "commit", "-qam", "the project's mise.toml")
	return root
}

const pinsInclude = `include = [".mise/autark8s.toml"]`

func TestAnUpdateWritesThePinsFileAndIncludesItWhateverTheProjectWrote(t *testing.T) {
	t.Parallel()
	pins, err := project.Pins()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		head, tail string
		include    []string
		kept       []string
	}{
		"no include": {
			tail:    "\n[tools]\n# ask Mona\npython = '3.10.1' # for us\nmine = \"1\"\n",
			include: []string{project.PinsPath},
			kept:    []string{pinsInclude + "\n\n[tools.autark8s]", "# ask Mona\npython = '3.10.1' # for us\nmine = \"1\"\n"},
		},
		"keys at the top": {
			head:    "# ours\nmin_version = \"2030.1.0\" # note\n\n",
			include: []string{project.PinsPath},
			kept:    []string{"# ours\nmin_version = \"2030.1.0\" # note\n" + pinsInclude + "\n"},
		},
		"includes of its own": {
			head:    "include = [\n  # shared by our projects\n  \"./shared.toml\",\n  \"./last.toml\",\n]\n\n",
			include: []string{project.PinsPath, "./shared.toml", "./last.toml"},
			kept:    []string{"  # shared by our projects\n  \"./shared.toml\",\n  \"./last.toml\",\n]\n"},
		},
		"the release's include among its own": {
			head:    "include = [\n  \"./shared.toml\",\n  \"git::https://github.com/a-h-i/autark8s.git//autark8s-tools/mise.toml?ref=v0.2.0\",\n  \"./last.toml\",\n]\n\n",
			tail:    "\n[tools.autark8s-tools]\nversion = \"v0.2.0\"\n\n[tools]\nprettier = \"3.10.2\"\nmine = \"1\"\n",
			include: []string{"./shared.toml", project.PinsPath, "./last.toml"},
			kept:    []string{"[tools]\nmine = \"1\"\n"},
		},
		"the pins file already included": {
			head:    "include = [\"./shared.toml\", \".mise/autark8s.toml\"]\n\n",
			include: []string{"./shared.toml", project.PinsPath},
			kept:    []string{"include = [\"./shared.toml\", \".mise/autark8s.toml\"]\n"},
		},
		"no final newline": {tail: "\n[tools.mine]\nversion = \"1\"", include: []string{project.PinsPath}, kept: []string{"[tools.mine]\nversion = \"1\""}},
	} {
		t.Run(name, func(t *testing.T) {
			root := embeddedProject(t, c.head, c.tail)
			var inputs []string
			if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered(), Run: lockInputs(t, root, &inputs)}); err != nil {
				t.Fatal(err)
			}
			if got := parseMise(t, inputs[0]).Include; !slices.Equal(got, c.include) {
				t.Errorf("include %v, want %v", got, c.include)
			}
			for _, kept := range c.kept {
				if !strings.Contains(inputs[0], kept) {
					t.Errorf("lost %q in\n%s", kept, inputs[0])
				}
			}
			if got := git(t, root, "show", "HEAD:"+project.PinsPath); got != strings.TrimSpace(string(pins)) {
				t.Errorf("the commit's pins file is not the CLI's:\n%s", got)
			}
		})
	}
}

func TestAnUpdateTakesTheArchiveOutOfAListHoweverItIsWritten(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ list, want string }{
		"one line":                              {`["autark8s", "autark8s-tools"]`, `["autark8s"]`},
		"one line, a comma at the end":          {`["autark8s", "autark8s-tools",]`, `["autark8s",]`},
		"alone on one line, a comma at the end": {`["autark8s-tools",]`, `[]`},
		"a line each":                           {"[\n  \"autark8s\",\n  \"autark8s-tools\"\n]", "[\n  \"autark8s\",\n]"},
		"a line each, a comma at the end":       {"[\n  \"autark8s\", # ours\n  \"autark8s-tools\",\n]", "[\n  \"autark8s\", # ours\n]"},
		"a line each, first":                    {"[\n  \"autark8s-tools\",\n  \"autark8s\",\n]", "[\n  \"autark8s\",\n]"},
		"twice, a comment between":              {"[\n  \"autark8s\",\n  \"autark8s-tools\", # ask Mona\n  \"autark8s-tools\",\n]", "[\n  \"autark8s\",\n   # ask Mona\n]"},
		"twice on one line":                     {`["autark8s", "autark8s-tools", "autark8s-tools"]`, `["autark8s"]`},
		"twice on one line, and nothing else":   {`["autark8s-tools", "autark8s-tools"]`, `[ ]`},
		"alone, a comma at the end":             {"[\n  \"autark8s-tools\",\n]", "[\n]"},
		"a comma on the next line":              {"[\n  \"autark8s-tools\"\n  , \"autark8s\"\n]", "[\n   \"autark8s\"\n]"},
		"a comment before the comma":            {"[\n  \"autark8s-tools\"\n  # ask Mona\n  , \"autark8s\"\n]", "[\n  # ask Mona\n   \"autark8s\"\n]"},
	} {
		t.Run(name, func(t *testing.T) {
			const key = "\n[settings]\nminimum_release_age_excludes = "
			root := embeddedProject(t, "", key+c.list+"\n")
			if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()}); err != nil {
				t.Fatal(err)
			}
			got := read(t, root, "mise.toml")
			parseMise(t, got)
			if !strings.HasSuffix(got, key+c.want+"\n") {
				t.Errorf("want the list %s in\n%s", c.want, got)
			}
		})
	}
}

func TestAnUpdateWritesTheCompletionFileIntoItsCommit(t *testing.T) {
	t.Parallel()
	completion, err := project.Completion()
	if err != nil {
		t.Fatal(err)
	}
	for name, old := range map[string]string{"new": "", "changed": "[settings]\nexperimental = false\n"} {
		t.Run(name, func(t *testing.T) {
			root := embeddedProject(t, "", "")
			if old != "" {
				write(t, root, project.CompletionPath, old)
				git(t, root, "add", project.CompletionPath)
				git(t, root, "commit", "-qm", "an edited completion file")
			}
			if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()}); err != nil {
				t.Fatal(err)
			}
			if got := git(t, root, "show", "HEAD:"+project.CompletionPath); got != strings.TrimSpace(string(completion)) {
				t.Errorf("the commit's completion file is not the CLI's:\n%s", got)
			}
		})
	}
}

func TestAnUpdateReplacesAChangedPinsFile(t *testing.T) {
	t.Parallel()
	root := embeddedProject(t, pinsInclude+"\n\n", "")
	write(t, root, project.PinsPath, "[tools]\npython = \"3.10.1\"\n")
	git(t, root, "add", project.PinsPath)
	git(t, root, "commit", "-qm", "an edited pins file")
	before := read(t, root, "mise.toml")
	if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()}); err != nil {
		t.Fatal(err)
	}
	pins, _ := project.Pins()
	if got := read(t, root, project.PinsPath); got != string(pins) {
		t.Errorf("the pins file is not the CLI's:\n%s", got)
	}
	if got, want := read(t, root, "mise.toml"), strings.ReplaceAll(before, "v0.2.0", "v0.2.1"); got != want {
		t.Errorf("mise.toml:\n%s\nwant:\n%s", got, want)
	}
}

func TestAnUpdateNamesTheReleasesToolsTheProjectPinsItself(t *testing.T) {
	t.Parallel()
	root := embeddedProject(t, "", "\n[tools]\nkubectl = \"1.30.0\"\nmine = \"1\"\n\n[tools.python]\nversion = \"3.10.1\"\n")
	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()})
	if err != nil {
		t.Fatal(err)
	}
	if want := "mise.toml pins kubectl, python itself"; !strings.Contains(res.out, want) {
		t.Errorf("no %q in:\n%s", want, res.out)
	}
	if got := read(t, root, "mise.toml"); !strings.Contains(got, "kubectl = \"1.30.0\"") {
		t.Errorf("the project's own pin is gone:\n%s", got)
	}
}

func TestAnUpdateStopsOnAnIncludeItCannotExtend(t *testing.T) {
	t.Parallel()
	for name, head := range map[string]string{"is not a list": "include = \"./shared.toml\"\n\n", "is an empty list": "include = []\n\n"} {
		t.Run(name, func(t *testing.T) {
			root := embeddedProject(t, head, "")
			res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()})
			if err == nil || !strings.Contains(err.Error(), "include "+name) || !strings.Contains(res.out, "--continue") {
				t.Fatalf("got %v\n%s", err, res.out)
			}
			if len(res.calls.list) > 0 {
				t.Errorf("ran %v", res.calls.list)
			}
		})
	}
}

func TestAnUpdateGoesOnOnceTheIncludeIsFixed(t *testing.T) {
	t.Parallel()
	root := embeddedProject(t, "include = \"./shared.toml\"\n\n", "")
	o := update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()}
	if _, err := runUpdate(t, root, o); err == nil {
		t.Fatal("the update did not stop")
	}
	write(t, root, "mise.toml", strings.Replace(read(t, root, "mise.toml"), `include = "./shared.toml"`, `include = ["./shared.toml"]`, 1))
	if res, err := runWith(t, root, o, update.Continue); err != nil {
		t.Fatalf("continue: %v\n%s", err, res.out)
	}
	if left := git(t, root, "status", "--porcelain"); left != "" {
		t.Errorf("left uncommitted:\n%s", left)
	}
	if got := parseMise(t, git(t, root, "show", "HEAD:mise.toml")).Include; !slices.Equal(got, []string{project.PinsPath, "./shared.toml"}) {
		t.Errorf("include %v", got)
	}
}

func TestAnUpdateKeepsAMiseFileThatIsNotItsOwn(t *testing.T) {
	t.Parallel()
	link := func(t *testing.T, root, file string) {
		write(t, root, "elsewhere.toml", "mine\n")
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "elsewhere.toml"), filepath.Join(root, file)); err != nil {
			t.Fatal(err)
		}
	}
	for name, place := range map[string]func(t *testing.T, root, file string){
		"untracked": func(t *testing.T, root, file string) { write(t, root, file, "mine\n") },
		"a link":    link,
		"a tracked link": func(t *testing.T, root, file string) {
			link(t, root, file)
			git(t, root, "add", "elsewhere.toml", file)
			git(t, root, "commit", "-qm", "a link")
		},
	} {
		for _, file := range []string{project.PinsPath, project.CompletionPath} {
			t.Run(name+" "+file, func(t *testing.T) {
				root := embeddedProject(t, "", "")
				place(t, root, file)
				if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()}); err == nil || !strings.Contains(err.Error(), file) {
					t.Fatalf("got %v", err)
				}
				if got := read(t, root, file); got != "mine\n" {
					t.Errorf("the file is now:\n%s", got)
				}
			})
		}
	}
}

func TestAnUpdateStopsOnAnIgnoredMiseFile(t *testing.T) {
	t.Parallel()
	for rule, file := range map[string]string{".mise/": project.PinsPath, ".mise/conf.d/": project.CompletionPath} {
		t.Run(rule, func(t *testing.T) {
			root := embeddedProject(t, "", "")
			write(t, root, ".gitignore", read(t, root, ".gitignore")+"\n"+rule+"\n")
			git(t, root, "commit", "-qam", "ignore "+rule)
			_, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()})
			if err == nil || !strings.Contains(err.Error(), file+" is ignored") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestUpdateRefusesAProjectOnACheckoutsFolder(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.1")
	write(t, root, "mise.toml", pinsInclude+"\n\n[env]\nAUTARK8S_PLATFORM = \"{{config_root}}/../kubernetes\"\n")
	collection := "../dist/autark8s-host-0.0.0.tar.gz"
	write(t, root, "ansible/requirements.yml", "collections:\n  - name: "+collection+"\n    type: file\n")
	git(t, root, "commit", "-qam", "a folder")
	start := git(t, root, "rev-parse", "HEAD")
	if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.1.1", "v0.2.0"), Snapshots: update.Registered()}); err == nil || !strings.Contains(err.Error(), "follows that checkout") || !strings.Contains(err.Error(), collection) {
		t.Errorf("got %v", err)
	}
	unchanged(t, root, start)
}

func TestUpdateNamesAMirrorOfThePlatformsCollectionWithoutItsCredentials(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.1")
	write(t, root, "ansible/requirements.yml", "collections:\n  - name: https://user:secret@example.com/autark8s-host-0.1.1.tar.gz\n    type: url\n")
	git(t, root, "commit", "-qam", "a mirror")
	_, err := runUpdate(t, root, update.Options{Releases: releases("v0.1.1", "v0.2.0"), Snapshots: update.Registered()})
	if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "ansible/requirements.yml: the platform's collection on line 2") {
		t.Errorf("got %v", err)
	}
}
