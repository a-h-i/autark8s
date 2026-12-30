// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/pelletier/go-toml/v2"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

// StarterArchiveComments are the comments about the archive that `autark8s init` of v0.1.1 wrote, by the entry below each.
var StarterArchiveComments = map[string]string{
	"include":            "# The tools the autark8s scripts run, as release v0.1.1 pins them. A pin in [tools] below wins.\n",
	"[tool_alias]\n":     "# The autark8s CLI and the autark8s scripts and checks: two archives of one release.\n",
	"[tools.autark8s]\n": "# Keep both on the release the include above names.\n",
}

// includedPins gives includePins the text an update to tag gives it: mise.toml once its pins are rewritten.
func includedPins(t *testing.T, doc, tag string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, miseFile)
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	pins := &pinSet{root: dir, files: map[string][]byte{}}
	if err := pins.scanMise(); err != nil {
		t.Fatal(err)
	}
	if _, err := pins.apply(tag, nil); err != nil {
		t.Fatal(err)
	}
	pinned, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := includePins(pinned)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func includeOf(t *testing.T, text string) []string {
	t.Helper()
	var config struct {
		Include []string
		Tools   map[string]any
	}
	if err := toml.Unmarshal([]byte(text), &config); err != nil {
		t.Fatalf("%v in\n%s", err, text)
	}
	return config.Include
}

// starterMiseToml is mise.toml of a project that v0.1.1 made.
func starterMiseToml(t *testing.T) string {
	t.Helper()
	const file = "legacy-mise.toml.tmpl"
	tmpl := template.Must(template.New(file).Delims("[[", "]]").ParseFiles(filepath.Join("testdata", file)))
	var out bytes.Buffer
	if err := tmpl.Execute(&out, map[string]string{"Release": "v0.1.1", "Repository": release.Repository, "Folder": ""}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestThePinsFileIsIncludedWhateverTheProjectWrote(t *testing.T) {
	t.Parallel()
	const pinsInclude = `include = [".mise/autark8s.toml"]`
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
		"the pins file already included": {
			head:    "include = [\"./shared.toml\", \".mise/autark8s.toml\"]\n\n",
			include: []string{"./shared.toml", project.PinsPath},
			kept:    []string{"include = [\"./shared.toml\", \".mise/autark8s.toml\"]\n"},
		},
		"no final newline": {tail: "\n[tools.mine]\nversion = \"1\"", include: []string{project.PinsPath}, kept: []string{"[tools.mine]\nversion = \"1\""}},
	} {
		t.Run(name, func(t *testing.T) {
			got := includedPins(t, c.head+"[tools.autark8s]\nversion = \"v0.2.0\"\n"+c.tail, "v0.2.1")
			if include := includeOf(t, got); !slices.Equal(include, c.include) {
				t.Errorf("include %v, want %v", include, c.include)
			}
			for _, kept := range c.kept {
				if !strings.Contains(got, kept) {
					t.Errorf("lost %q in\n%s", kept, got)
				}
			}
		})
	}
}

func TestTheArchiveLeavesAListHoweverItIsWritten(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ list, want string }{
		"one line":                              {`["autark8s", "autark8s-tools"]`, `["autark8s"]`},
		"one line, a comma at the end":          {`["autark8s", "autark8s-tools",]`, `["autark8s",]`},
		"alone on one line, a comma at the end": {`["autark8s-tools",]`, `[]`},
		"a line each":                           {"[\n  \"autark8s\",\n  \"autark8s-tools\"\n]", "[\n  \"autark8s\",\n]"},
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
			got := includedPins(t, "[tools.autark8s]\nversion = \"v0.2.0\"\n"+key+c.list+"\n", "v0.2.1")
			includeOf(t, got)
			if !strings.HasSuffix(got, key+c.want+"\n") {
				t.Errorf("want the list %s in\n%s", c.want, got)
			}
		})
	}
}

func TestTheArchivesCommentsGoHoweverTheyAreWritten(t *testing.T) {
	t.Parallel()
	const tools, alias, pins = "[tools.autark8s-tools]\n", "[tool_alias]\n", "[tools.autark8s]\n"
	starter := StarterArchiveComments
	for name, c := range map[string]struct {
		above, comment string
		// kept is what remains of comment, whole lines.
		kept string
	}{
		"as init wrote them":            {},
		"a wrapped header":              {above: "include", comment: "# The tools the autark8s scripts\n# run, as release v0.1.1 pins\n# them. A pin in [tools] below\n# wins.\n"},
		"an edited header":              {above: "include", comment: "# Tools for the autark8s scripts and checks, as release v0.1.1 pins them\n"},
		"a wrapped alias comment":       {above: alias, comment: "# The autark8s\n# CLI and the autark8s scripts and checks:\n# two archives of one release.\n"},
		"an edited alias comment":       {above: alias, comment: "#The CLI and the scripts ship as separate archives\n"},
		"a blank line below":            {above: alias, comment: "# The CLI and the scripts are two archives.\n\n", kept: "\n"},
		"an edited pin comment":         {above: pins, comment: "# keep both of these at the version\n# of the include\n"},
		"a note on the line below":      {above: pins, comment: "# Keep both on the release the include above names\n# ask Mona\n", kept: "# ask Mona\n"},
		"a comment on a removed line":   {above: tools, comment: tools + "bin = \"x\" # our mirror\n"},
		"kept: rollback":                {above: pins, comment: "# Keep both versions for rollback.\n", kept: "# Keep both versions for rollback.\n"},
		"kept: rollback, wrapped":       {above: pins, comment: "# Keep both versions of the release\n# until the include moves.\n", kept: "# Keep both versions of the release\n# until the include moves.\n"},
		"kept: a note in the same line": {above: pins, comment: "# Keep both on the release the include above names. Ask Mona before a bump.\n", kept: "# Keep both on the release the include above names. Ask Mona before a bump.\n"},
		"kept: the archive's name":      {above: pins, comment: "# Do not add autark8s-tools again.\n", kept: "# Do not add autark8s-tools again.\n"},
		"kept: the project's scripts":   {above: pins, comment: "# Our autark8s scripts pin their tools here.\n", kept: "# Our autark8s scripts pin their tools here.\n"},
		"kept: the project's archives":  {above: alias, comment: "# The autark8s CLI comes from our release archives.\n", kept: "# The autark8s CLI comes from our release archives.\n"},
		"kept: aliases":                 {above: alias, comment: "# Where our own scripts  come from.\n", kept: "# Where our own scripts  come from.\n"},
		"kept: another include":         {above: "include", comment: "# Both files pin the same python version.\n", kept: "# Both files pin the same python version.\n"},
		"kept: another entry":           {above: "[tools]\n", comment: "# Keep both on the release the include above names.\n", kept: "# Keep both on the release the include above names.\n"},
		"kept: in the archive's table":  {above: tools, comment: tools + "# our mirror\n", kept: "# our mirror\n"},
	} {
		t.Run(name, func(t *testing.T) {
			project := starterMiseToml(t)
			clean := project
			for _, comment := range starter {
				if strings.Count(clean, comment) != 1 {
					t.Fatalf("the project's mise.toml has no %q", comment)
				}
				clean = strings.Replace(clean, comment, "", 1)
			}
			before := project
			if c.above != "" {
				if old := starter[c.above]; old != "" {
					before = strings.Replace(before, old, c.comment, 1)
				} else if c.above == tools {
					before = strings.Replace(before, tools, c.comment, 1)
				} else {
					before = strings.Replace(before, "\n"+c.above, "\n"+c.comment+c.above, 1)
				}
			}
			got, want := includedPins(t, before, "v0.2.0"), includedPins(t, clean, "v0.2.0")
			switch c.above {
			case "":
			case "include":
				want = strings.Replace(want, "\ninclude", "\n"+c.kept+"include", 1)
			case tools:
				want = strings.Replace(want, "\n\n[tools]\n", "\n"+c.kept+"\n[tools]\n", 1)
			default:
				want = strings.Replace(want, "\n"+c.above, "\n"+c.kept+c.above, 1)
			}
			if got != want {
				t.Errorf("from\n%s\ngot\n%s\nwant\n%s", before, got, want)
			}
		})
	}
}
