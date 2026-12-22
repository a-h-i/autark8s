// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

type miseConfig struct {
	Include    []string
	MinVersion any `toml:"min_version"`
	Tools      map[string]any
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

func TestAnUpdateSetsItsOwnToolPinsHoweverTheProjectWroteThem(t *testing.T) {
	starter, err := project.MiseFile(project.Tools{Release: "v0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	want := parseMise(t, string(starter))
	for name, c := range map[string]struct {
		head, tail string
		kept       []string
	}{
		"plain versions": {
			tail: "\n[tools]\n# ask Mona\npython = '3.10.1' # for us\nmine = \"1\"\n",
			kept: []string{"# ask Mona\npython = \"3.13.18\" # for us\nmine = \"1\"\n"},
		},
		"several versions": {tail: "\n[tools]\npython = [\"3.10.1\", \"3.11\"]\nmine = [\"1\", \"2\"]\n", kept: []string{"mine = [\"1\", \"2\"]\n"}},
		"options in a table": {
			tail: "\n[tools.python]\nversion = \"3.10.1\"\nvirtualenv = \".venv\"\n\n[tools.mine]\nversion = \"1\"\nbin = \"m\"\n",
			kept: []string{"[tools.mine]\nversion = \"1\"\nbin = \"m\"\n"},
		},
		"an inline table":   {tail: "\n[tools]\npython = { version = \"3.10.1\" }\nmine = { version = \"1\" }\n", kept: []string{"mine = { version = \"1\" }\n"}},
		"dotted options":    {tail: "\n[tools]\npython.version = \"3.10.1\"\nmine.version = \"1\"\n", kept: []string{"mine.version = \"1\"\n"}},
		"keys at the top":   {head: "tools.python = \"3.10.1\"\ntools.mine = \"1\"\n\n", kept: []string{"tools.mine = \"1\"\n"}},
		"no tools table":    {tail: "\n[tools.mine]\nversion = \"1\"\n\n[settings]\njobs = 2\n", kept: []string{"[tools.mine]\nversion = \"1\"\n\n[settings]\njobs = 2\n"}},
		"no final newline":  {tail: "\n[tools.mine]\nversion = \"1\"", kept: []string{"[tools.mine]\nversion = \"1\"\n"}},
		"its own minimum":   {head: "# ours\nmin_version = \"2030.1.0\" # note\n\n", tail: "\n[tools]\nmine = \"1\"\n", kept: []string{"# ours\nmin_version = \"2026.12.5\" # note\n"}},
		"a table of minima": {head: "min_version = { hard = \"2025.1.0\" }\n\n", tail: "\n[tools]\nmine = \"1\"\n"},
		"an asset of its own": {
			tail: "\n[tools]\nmine = \"1\"\n\n[tools.\"github:grafana/loki\"]\nversion = \"v2.9.0\"\n\n[tools.\"github:grafana/loki\".platforms]\nlinux-x64 = { asset_pattern = \"x\" }\n\n# Ours.\n[settings]\njobs = 2\n",
			kept: []string{"# Ours.\n[settings]\njobs = 2\n"},
		},
		"includes of its own": {
			head: "include = [\n  # shared by our projects\n  \"./shared.toml\",\n  \"git::https://github.com/a-h-i/autark8s.git//mise/adopter.toml?ref=v0.2.0\",\n  \"./last.toml\",\n]\n\n",
			tail: "\n[tools]\nmine = \"1\"\n",
			kept: []string{"include = [\n  # shared by our projects\n  \"./shared.toml\",\n  \"./last.toml\",\n]\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := embeddedProject(t, c.head, c.tail)
			mine := parseMise(t, read(t, root, "mise.toml")).Tools["mine"]
			var inputs []string
			if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered(), Run: lockInputs(t, root, &inputs)}); err != nil {
				t.Fatal(err)
			}
			got := parseMise(t, inputs[0])
			if got.MinVersion != want.MinVersion {
				t.Errorf("min_version %v, want %v", got.MinVersion, want.MinVersion)
			}
			for tool, definition := range want.Tools {
				if tool != "autark8s" && !reflect.DeepEqual(got.Tools[tool], definition) {
					t.Errorf("%s is %v, want %v", tool, got.Tools[tool], definition)
				}
			}
			if !reflect.DeepEqual(got.Tools["mine"], mine) {
				t.Errorf("the project's own tool is %v, want %v", got.Tools["mine"], mine)
			}
			for _, kept := range c.kept {
				if !strings.Contains(inputs[0], kept) {
					t.Errorf("lost %q in\n%s", kept, inputs[0])
				}
			}
			if strings.Contains(inputs[0], "autark8s.git//") {
				t.Errorf("still includes the platform's list:\n%s", inputs[0])
			}
		})
	}
}

func TestAnUpdateStopsOnToolsInOneInlineTable(t *testing.T) {
	root := newProject(t, "v0.1.1")
	write(t, root, "ansible/requirements.yml", strings.ReplaceAll(read(t, root, "ansible/requirements.yml"), "0.1.1", "0.2.0"))
	write(t, root, "mise.toml", "tools = { autark8s = \"v0.2.0\", mine = \"1\" }\n")
	git(t, root, "commit", "-qam", "inline tools")
	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()})
	if err == nil || !strings.Contains(err.Error(), "[tools] table") || !strings.Contains(res.out, "--continue") {
		t.Fatalf("got %v\n%s", err, res.out)
	}
	if len(res.calls.list) > 0 {
		t.Errorf("ran %v", res.calls.list)
	}
}

func TestUpdateRefusesAProjectOnACheckoutsFolder(t *testing.T) {
	root := newProject(t, "v0.1.1")
	mise, err := project.MiseFile(project.Tools{Folder: ".."})
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "mise.toml", string(mise))
	collection := "../dist/autark8s-host-0.0.0.tar.gz"
	write(t, root, "ansible/requirements.yml", "collections:\n  - name: "+collection+"\n    type: file\n")
	git(t, root, "commit", "-qam", "a folder")
	start := git(t, root, "rev-parse", "HEAD")
	if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.1.1", "v0.2.0"), Snapshots: update.Registered()}); err == nil || !strings.Contains(err.Error(), "follows that checkout") || !strings.Contains(err.Error(), collection) {
		t.Errorf("got %v", err)
	}
	unchanged(t, root, start)
}
