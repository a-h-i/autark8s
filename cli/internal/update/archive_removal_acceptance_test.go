// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

const archiveRepo = "git::https://github.com/a-h-i/autark8s.git//"

func archiveCommand(t *testing.T, build string, args ...string) (string, error) {
	t.Helper()
	var output bytes.Buffer
	c := cmd.NewWith(build, func(string) release.Verifier { return fakeVerifier{} })
	c.SetOut(&output)
	c.SetErr(&output)
	c.SetIn(strings.NewReader(""))
	c.SetArgs(args)
	err := c.Execute()
	return output.String(), err
}

func archiveMise(t *testing.T, root string) map[string]any {
	t.Helper()
	var config map[string]any
	if err := toml.Unmarshal([]byte(read(t, root, "mise.toml")), &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func TestArchiveAcceptanceInit(t *testing.T) {
	for _, tag := range []string{"v0.2.0", "v0.2.0-rc.3"} {
		t.Run(tag, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "keep", "local")
			if _, err := archiveCommand(t, tag, "init", root); err != nil {
				t.Fatal(err)
			}
			config := archiveMise(t, root)
			if !reflect.DeepEqual(config["include"], []any{archiveRepo + "mise/adopter.toml?ref=" + tag}) {
				t.Errorf("release include %v", config["include"])
			}
			if strings.Contains(read(t, root, "mise.toml"), "autark8s-tools") {
				t.Error("starter still refers to archive")
			}
			tools := config["tools"].(map[string]any)
			cli := tools["autark8s"].(map[string]any)
			if cli["version"] != tag || cli["matching_regex"] != "^autark8s-[0-9]" {
				t.Errorf("CLI settings %v", cli)
			}
			if !strings.Contains(read(t, root, "ansible/requirements.yml"), "releases/download/"+tag+"/autark8s-host-"+strings.TrimPrefix(tag, "v")+".tar.gz") {
				t.Error("wrong collection release")
			}
			if !strings.Contains(read(t, root, "AGENTS.md"), "https://autark8s.org/docs/v0.2/") {
				t.Error("wrong documentation line")
			}
			t.Run("local override", func(t *testing.T) { archiveMiseControl(t, root, config["include"].([]any)[0].(string), true) })
			if read(t, root, "keep") != "local" {
				t.Error("overwrote unrelated file")
			}
		})
	}
	for _, verb := range []string{"init", "update"} {
		t.Run(verb+" flags", func(t *testing.T) {
			help, err := archiveCommand(t, "v0.2.0", verb, "--help")
			if err != nil || strings.Contains(help, "--tools") || strings.Contains(help, "--checkout") {
				t.Errorf("unexpected release help: %v", err)
			}
			for _, flag := range []string{"--tools", "--checkout"} {
				root := t.TempDir()
				args := []string{verb, flag, "v0.2.0"}
				if verb == "init" {
					args = append(args, root)
				} else {
					args = append(args, "--project", root)
				}
				if _, err := archiveCommand(t, "v0.2.0", args...); err == nil || !strings.Contains(err.Error(), "unknown flag: "+flag) {
					t.Errorf("%s accepted or misdiagnosed: %v", flag, err)
				}
				if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
					t.Error("wrote destination")
				}
			}
		})
	}
}

func TestArchiveAcceptanceCheckout(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	from := filepath.Join(base, "invoke here")
	if err := os.Mkdir(from, 0700); err != nil {
		t.Fatal(err)
	}
	checkout := filepath.Join(base, "local checkout")
	if err := os.Symlink(repo, checkout); err != nil {
		t.Fatal(err)
	}
	t.Chdir(from)
	for label, arg := range map[string]string{"absolute": checkout, "relative": "../local checkout"} {
		t.Run(label, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "separate project")
			if _, err := archiveCommand(t, "dev", "init", "--checkout", arg, dest); err != nil {
				t.Fatal(err)
			}
			config := archiveMise(t, dest)
			includes, ok := config["include"].([]any)
			if !ok || len(includes) != 1 {
				t.Fatalf("includes %v", includes)
			}
			include := includes[0].(string)
			resolved, err := filepath.EvalSymlinks(filepath.Join(dest, include))
			if filepath.IsAbs(include) || err != nil || resolved != filepath.Join(repo, "mise/adopter.toml") {
				t.Errorf("invalid local include %s: %v", include, err)
			}
			if _, ok := config["tools"].(map[string]any)["autark8s"]; ok {
				t.Error("dev CLI shadowed by release pin")
			}
			t.Run("development PATH", func(t *testing.T) { archiveMiseControl(t, dest, include, false) })
			var req struct{ Collections []struct{ Name, Type string } }
			if err := yaml.Unmarshal([]byte(read(t, dest, "ansible/requirements.yml")), &req); err != nil || len(req.Collections) == 0 {
				t.Fatalf("invalid collection requirements: %v", err)
			}
			collection := req.Collections[0]
			if collection.Type != "file" || filepath.IsAbs(collection.Name) {
				t.Fatalf("expected relative collection, got %v", collection)
			}
			dir := filepath.Dir(filepath.Join(dest, collection.Name))
			owner, err := filepath.EvalSymlinks(filepath.Dir(dir))
			if err != nil || owner != repo || filepath.Base(dir) != "dist" || filepath.Base(collection.Name) != "autark8s-host-0.0.0.tar.gz" {
				t.Errorf("wrong checkout collection %s", collection.Name)
			}
		})
	}
	for label, args := range map[string][]string{"missing": nil, "incomplete": {"--checkout", t.TempDir()}, "tools folder": {"--checkout", filepath.Join(checkout, "autark8s-tools")}} {
		t.Run(label, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "project")
			_, err := archiveCommand(t, "dev", append(append([]string{"init"}, args...), dest)...)
			if err == nil || (!strings.Contains(err.Error(), "checkout") && !strings.Contains(err.Error(), "adopter.toml")) || strings.Contains(err.Error(), "unknown flag") {
				t.Errorf("expected actionable checkout refusal, got %v", err)
			}
			if files, err := os.ReadDir(dest); (err != nil && !os.IsNotExist(err)) || len(files) > 0 {
				t.Error("wrote partial project")
			}
		})
	}
}

const archiveFixture = `include = ["./shared.toml", "git::https://github.com/a-h-i/autark8s.git//autark8s-tools/mise.toml?ref=TAG"]

[tool_alias]
autark8s = "github:a-h-i/autark8s"
autark8s-tools = "github:example/custom-download"
autark8s-tools-local = "github:example/local"

[tools.autark8s]
version = "TAG"
matching_regex = "^autark8s-[0-9]"

[tools.autark8s-tools]
version = "TAG"
matching_regex = "^custom-"
asset_pattern = "custom-*.tar.gz"

[tools.autark8s-tools.platforms.linux-x64]
asset_pattern = "linux-only.tar.gz"

[tools]
# local override
python = "3.13.9"
autark8s-tools-local = "1.2.3"

[settings]
minimum_release_age_excludes = ["autark8s-tools-local", "autark8s-tools", "autark8s", "other"]
task.output = "keep-order"

[tasks.local]
run = "echo autark8s-tools"
`

func archiveProject(t *testing.T, from string, mixed, tracked bool) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Fixture")
		t.Setenv("GIT_"+who+"_EMAIL", "fixture@example.org")
	}
	root := t.TempDir()
	if _, err := archiveCommand(t, from, "init", root); err != nil {
		t.Fatal(err)
	}
	mise := strings.ReplaceAll(archiveFixture, "TAG", from)
	if mixed {
		mise = strings.Replace(mise, "[tools.autark8s-tools]\nversion = \""+from+"\"", "[tools.autark8s-tools]\nversion = \"v0.1.0\"", 1)
	}
	write(t, root, "mise.toml", mise)
	write(t, root, "shared.toml", "# adopter include\n")
	if tracked {
		write(t, root, "mise.lock", "old lock\n")
	}
	git(t, root, "init", "-q")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "fixture")
	return root
}

func archiveExpected(t *testing.T, root, tag string) map[string]any {
	t.Helper()
	config := archiveMise(t, root)
	config["include"] = []any{"./shared.toml", archiveRepo + "mise/adopter.toml?ref=" + tag}
	delete(config["tool_alias"].(map[string]any), "autark8s-tools")
	tools := config["tools"].(map[string]any)
	delete(tools, "autark8s-tools")
	tools["autark8s"].(map[string]any)["version"] = tag
	config["settings"].(map[string]any)["minimum_release_age_excludes"] = []any{"autark8s-tools-local", "autark8s", "other"}
	return config
}

func TestArchiveAcceptanceUpdate(t *testing.T) {
	for _, from := range []string{"v0.1.0", "v0.1.1", "v0.1.2", "v0.2.0-rc.1", "v0.2.0-rc.2"} {
		for _, target := range []string{"v0.2.0", "v0.2.0-rc.3"} {
			t.Run(from+" to "+target, func(t *testing.T) {
				root := archiveProject(t, from, false, target == "v0.2.0")
				if target == "v0.2.0" {
					archiveUpgrade(t, root, from, target, false)
				} else {
					archiveUpgrade(t, root, from, target, true)
					archiveUpgrade(t, root, target, "v0.2.0", false)
				}
			})
		}
	}
}

type archiveVerifier struct {
	fakeVerifier
	checked []string
}

func (v *archiveVerifier) Tools(tag string) error {
	v.checked = append(v.checked, tag)
	return nil
}

func archiveUpgrade(t *testing.T, root, from, target string, explicit bool) {
	t.Helper()
	expected := archiveExpected(t, root, target)
	before := read(t, root, "mise.toml")
	var locked []string
	verifier := &archiveVerifier{}
	options := update.Options{Releases: releases(from, target), Snapshots: update.Registered(), Verify: verifier}
	options.Confirm = func(prompt string) (bool, error) {
		if !strings.Contains(prompt, "mise install") {
			t.Errorf("unexpected confirmation: %s", prompt)
		}
		return false, nil
	}
	if explicit {
		options.To = target
		options.Releases = releases(from, target, "v0.2.0")
	}
	options.Run = func(dir, name string, args ...string) error {
		if dir != root || name != "mise" || !slices.Equal(args, []string{"lock"}) {
			return fmt.Errorf("unexpected command %s %v", name, args)
		}
		locked = append(locked, read(t, root, "mise.toml"))
		for _, note := range []string{"# keep alias note", "# keep tools note", "# keep task note", "# local override"} {
			if strings.Contains(before, note) && strings.Count(locked[len(locked)-1], note) != 1 {
				t.Errorf("comment %q lost or duplicated before lock", note)
			}
		}
		if !reflect.DeepEqual(archiveMise(t, root), expected) {
			return errors.New("mise lock saw stale archive configuration or changed adopter settings")
		}
		write(t, root, "mise.lock", "locked "+target+"\n")
		return nil
	}
	res, err := runUpdate(t, root, options)
	if len(verifier.checked) != 0 {
		t.Errorf("requested retired archive %v", verifier.checked)
	}
	if err != nil {
		t.Fatalf("update: %v\n%s", err, res.out)
	}
	if len(locked) != 1 || !reflect.DeepEqual(archiveMise(t, root), expected) || !strings.Contains(read(t, root, "mise.toml"), "# local override") {
		t.Error("wrong lock input or lost comment")
	}
	fresh := t.TempDir()
	if _, err := archiveCommand(t, target, "init", fresh); err != nil {
		t.Fatal(err)
	}
	starter := archiveMise(t, fresh)
	got := archiveMise(t, root)
	if !reflect.DeepEqual(starter["include"], got["include"].([]any)[1:]) || !reflect.DeepEqual(starter["tools"].(map[string]any)["autark8s"], got["tools"].(map[string]any)["autark8s"]) || !reflect.DeepEqual(starter["tool_alias"].(map[string]any)["autark8s"], got["tool_alias"].(map[string]any)["autark8s"]) {
		t.Error("managed pins differ from fresh init")
	}
	if git(t, root, "show", "HEAD:mise.lock") != "locked "+target || git(t, root, "status", "--porcelain") != "" {
		t.Error("lock not committed with release")
	}
	if !strings.Contains(read(t, root, "ansible/requirements.yml"), "releases/download/"+target+"/autark8s-host-"+strings.TrimPrefix(target, "v")+".tar.gz") {
		t.Error("collection pin did not follow release")
	}
}

func TestArchiveAcceptanceMixedPin(t *testing.T) {
	root := archiveProject(t, "v0.1.2", true, false)
	start := git(t, root, "rev-parse", "HEAD")
	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.1.2", "v0.2.0"), Snapshots: update.Registered()})
	if err == nil || !strings.Contains(err.Error(), "v0.1.0") || !strings.Contains(err.Error(), "v0.1.2") || len(res.calls.list) > 0 {
		t.Errorf("expected contradictory archive pin refusal, got %v %v", err, res.calls.list)
	}
	unchanged(t, root, start)
}

func TestArchiveAcceptanceRecovery(t *testing.T) {
	for _, action := range []string{"continue", "abort"} {
		t.Run(action, func(t *testing.T) {
			root := archiveProject(t, "v0.2.0-rc.2", false, action == "continue")
			start := git(t, root, "rev-parse", "HEAD")
			expected := archiveExpected(t, root, "v0.2.0")
			attempts := 0
			options := update.Options{Releases: releases("v0.2.0-rc.2", "v0.2.0"), Snapshots: update.Registered()}
			options.Run = func(dir, name string, args ...string) error {
				if dir != root || name != "mise" || !slices.Equal(args, []string{"lock"}) {
					return fmt.Errorf("unexpected command %s %v", name, args)
				}
				attempts++
				if !reflect.DeepEqual(archiveMise(t, root), expected) {
					t.Error("wrong configuration at lock")
				}
				if attempts == 1 {
					write(t, root, "mise.lock", "partial\n")
					return errors.New("fixture lock interrupted")
				}
				write(t, root, "mise.lock", "complete\n")
				return nil
			}
			if res, err := runUpdate(t, root, options); err == nil || !strings.Contains(err.Error(), "fixture lock interrupted") || !strings.Contains(res.out, "--continue") || !strings.Contains(res.out, "--abort") {
				t.Fatalf("wrong stop: %v %s", err, res.out)
			}
			if action == "abort" {
				aborted(t, root, start, options)
				return
			}
			if res, err := runWith(t, root, options, update.Continue); err != nil {
				t.Fatalf("continue: %v %s", err, res.out)
			}
			if attempts != 2 || git(t, root, "show", "HEAD:mise.lock") != "complete" || git(t, root, "rev-list", "--count", start+"..HEAD") != "1" || git(t, root, "status", "--porcelain") != "" {
				t.Error("resume did not commit one complete migration")
			}
		})
	}
}

func TestArchiveAcceptanceAlreadyMigrated(t *testing.T) {
	for _, target := range []string{"v0.2.0-rc.4", "v0.2.0", "v0.2.1"} {
		t.Run(target, func(t *testing.T) {
			from := "v0.2.0-rc.3"
			if target == "v0.2.1" {
				from = "v0.2.0"
			}
			root := archiveProject(t, from, false, true)
			config := archiveExpected(t, root, from)
			raw, err := toml.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			write(t, root, "mise.toml", "# local override\n"+string(raw))
			git(t, root, "commit", "-qam", "migrated fixture")
			archiveUpgrade(t, root, from, target, strings.Contains(target, "-rc."))
		})
	}
}

func TestArchiveAcceptanceSimulatedHandoff(t *testing.T) {
	for _, from := range []string{"v0.1.0", "v0.1.1", "v0.1.2", "v0.2.0-rc.1"} {
		t.Run(from, func(t *testing.T) {
			root := archiveProject(t, from, false, false)
			start := git(t, root, "rev-parse", "HEAD")
			for _, to := range []string{"", "v0.2.0-rc.2"} {
				target := to
				if target == "" {
					target = "v0.2.0"
				}
				h := &handoff{}
				verifier := &archiveVerifier{}
				_, err := runUpdate(t, root, update.Options{Build: buildinfo.Parse(from), Releases: releases(from, "v0.2.0-rc.2", "v0.2.0", "v0.3.0-rc.1"), To: to, Apply: true, Verify: verifier, Handoff: h.run})
				if err != nil {
					t.Fatal(err)
				}
				if h.cmd != cliOf(target) || h.dir != root || !slices.Contains(h.env, "AUTARK8S_UPDATE_TARGET_RUN="+from) || !slices.Equal(h.args, []string{"update", "--to", target, "--yes"}) {
					t.Errorf("unexpected handoff %s %s %v %v", h.dir, h.cmd, h.env, h.args)
				}
				if len(verifier.checked) > 0 {
					t.Errorf("launcher checked archive before handoff %v", verifier.checked)
				}
				unchanged(t, root, start)
			}
		})
	}
}

func TestArchiveAcceptanceEveryLock(t *testing.T) {
	const from = "v0.1.0"
	targets := []string{"v0.1.1", "v0.1.2", "v0.2.0", "v0.2.1"}
	root := archiveProject(t, from, false, true)
	verifier := &archiveVerifier{}
	options := update.Options{Releases: releases(append([]string{from}, targets...)...), Snapshots: update.Registered(), Verify: verifier}
	var inputs []map[string]any
	options.Run = func(dir, name string, args ...string) error {
		if dir != root || name != "mise" || !slices.Equal(args, []string{"lock"}) {
			return fmt.Errorf("unexpected command %s %v", name, args)
		}
		inputs = append(inputs, archiveMise(t, root))
		write(t, root, "mise.lock", fmt.Sprintf("step %d\n", len(inputs)))
		return nil
	}
	res, err := runUpdate(t, root, options)
	if err != nil {
		t.Errorf("multi-release update: %v %s", err, res.out)
	}
	if len(verifier.checked) > 0 {
		t.Errorf("requested retired archive %v", verifier.checked)
	}
	if len(inputs) != len(targets) {
		t.Fatalf("got %d locks for %d steps", len(inputs), len(targets))
	}
	for i, tag := range targets {
		var want map[string]any
		if err := toml.Unmarshal([]byte(strings.ReplaceAll(archiveFixture, "TAG", tag)), &want); err != nil {
			t.Fatal(err)
		}
		if i >= 2 {
			want["include"] = []any{"./shared.toml", archiveRepo + "mise/adopter.toml?ref=" + tag}
			delete(want["tool_alias"].(map[string]any), "autark8s-tools")
			delete(want["tools"].(map[string]any), "autark8s-tools")
			want["settings"].(map[string]any)["minimum_release_age_excludes"] = []any{"autark8s-tools-local", "autark8s", "other"}
		}
		if !reflect.DeepEqual(inputs[i], want) {
			t.Errorf("lock %d for %s has wrong pins or overrides: %v", i+1, tag, inputs[i])
		}
	}
}

func TestArchiveAcceptanceDefinitions(t *testing.T) {
	const from = "v0.2.0-rc.2"
	const header = "# The tools the autark8s scripts run, as release " + from + " pins them. A pin in [tools] below wins.\n"
	for label, definition := range map[string]string{
		"section": "",
		"scalar":  `autark8s-tools = "TAG"`,
		"quoted":  `"autark8s-tools" = "TAG"`,
		"inline":  `autark8s-tools = { version = "TAG", matching_regex = "^custom-", asset_pattern = "custom-*.tar.gz" }`,
		"dotted":  `tools.autark8s-tools.version = "TAG"`,
	} {
		t.Run(label, func(t *testing.T) {
			root := archiveProject(t, from, false, true)
			text := archiveFixture
			if definition != "" {
				start := strings.Index(text, "[tools.autark8s-tools]")
				end := strings.Index(text, "[tools]\n")
				text = text[:start] + text[end:]
				if label == "dotted" {
					start := strings.Index(text, "[tools]\n")
					end := strings.Index(text, "[settings]\n")
					text = text[:start] + text[end:]
					text = strings.Replace(text, "[tool_alias]", definition+"\n# keep tools note\n# local override\ntools.python = \"3.13.9\"\ntools.autark8s-tools-local = \"1.2.3\"\n\n[tool_alias]", 1)
				} else {
					text = strings.Replace(text, "[tools]\n", "[tools]\n"+definition+"\n", 1)
				}
			}
			text = strings.Replace(text, "autark8s-tools-local = \"github:example/local\"", "# keep alias note\nautark8s-tools-local = \"github:example/local\"", 1)
			text = strings.Replace(text, "[tools]\n", "# keep tools note\n[tools]\n", 1)
			text = strings.Replace(text, "task.output", "# keep task note\ntask.output", 1)
			text = strings.Replace(text, "[tool_alias]", "# The autark8s CLI and the autark8s scripts and checks: two archives of one release.\n[tool_alias]", 1)
			write(t, root, "mise.toml", header+strings.ReplaceAll(text, "TAG", from))
			git(t, root, "commit", "-qam", "custom definition")
			archiveUpgrade(t, root, from, "v0.2.0", false)
			got := read(t, root, "mise.toml")
			for _, note := range []string{"# keep alias note", "# keep tools note", "# keep task note", "# local override"} {
				if strings.Count(got, note) != 1 {
					t.Errorf("lost or duplicated %q", note)
				}
			}
			if strings.Contains(got, from) || strings.Contains(got, "two archives of one release") || strings.Contains(got, "tools the autark8s scripts run") {
				t.Error("obsolete managed comments survived")
			}
		})
	}
}

func TestArchiveAcceptanceDevFlags(t *testing.T) {
	for _, c := range []struct{ verb, flag string }{{"init", "--tools"}, {"update", "--checkout"}} {
		root := t.TempDir()
		args := []string{"--project", root, c.verb, c.flag, t.TempDir()}
		if c.verb == "init" {
			args = []string{"init", c.flag, t.TempDir(), root}
		}
		if _, err := archiveCommand(t, "dev", args...); err == nil || !strings.Contains(err.Error(), "unknown flag: "+c.flag) {
			t.Errorf("%s %s: %v", c.verb, c.flag, err)
		}
		if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
			t.Error("wrote destination")
		}
	}
}

func TestArchiveAcceptanceIgnoredLock(t *testing.T) {
	root := archiveProject(t, "v0.1.2", false, false)
	write(t, root, ".gitignore", "mise.lock\n")
	git(t, root, "commit", "-qam", "ignore lock")
	options := update.Options{Releases: releases("v0.1.2", "v0.2.0"), Snapshots: update.Registered()}
	options.Run = func(dir, name string, args ...string) error {
		if dir != root || name != "mise" || !slices.Equal(args, []string{"lock"}) {
			return errors.New("unexpected command")
		}
		write(t, dir, "mise.lock", "ignored\n")
		git(t, root, "check-ignore", "-q", "mise.lock")
		return nil
	}
	if _, err := runUpdate(t, root, options); err != nil {
		t.Fatal(err)
	}
	if read(t, root, "mise.lock") != "ignored\n" || git(t, root, "ls-files", "mise.lock") != "" {
		t.Error("ignored lock missing or tracked")
	}
}

func TestArchiveAcceptanceCheckoutPin(t *testing.T) {
	root := archiveProject(t, "v0.1.2", false, false)
	text := "include = [\"../checkout/mise/adopter.toml\"]\n[tools]\npython = \"3.13.9\"\n"
	write(t, root, "mise.toml", text)
	git(t, root, "commit", "-qam", "folder pin")
	start := git(t, root, "rev-parse", "HEAD")
	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.1.2", "v0.2.0"), Snapshots: update.Registered()})
	if err == nil || (!strings.Contains(err.Error(), "folder") && !strings.Contains(err.Error(), "checkout") && !strings.Contains(err.Error(), "mise/adopter.toml")) || len(res.calls.list) > 0 {
		t.Errorf("expected folder refusal, got %v %v", err, res.calls.list)
	}
	unchanged(t, root, start)
}

func archiveMiseControl(t *testing.T, project, include string, override bool) {
	t.Helper()
	mise, err := exec.LookPath("mise")
	if err != nil {
		t.Skip("mise not installed")
	}
	dir := t.TempDir()
	input := read(t, project, "mise.toml")
	if strings.Count(input, include) != 1 {
		t.Fatal("missing or duplicate release include")
	}
	text := strings.Replace(input, include, "./shared.toml", 1)
	if override {
		text = strings.Replace(text, "[tools]\n", "[tools]\npython = \"3.13.9\"\n", 1)
	}
	write(t, dir, "mise.toml", text)
	write(t, dir, "shared.toml", "[tools]\npython = \"3.13.18\"\n")
	if err := os.WriteFile(filepath.Join(dir, "autark8s"), []byte("#!/bin/sh\necho local-dev-cli\n"), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"exec", "--", "autark8s", "--version"}
	if override {
		args = []string{"ls", "--current", "--json", "python"}
	}
	command := exec.Command(mise, args...)
	command.Dir = dir
	command.Env = []string{"HOME=" + dir, "PATH=" + dir + ":/usr/bin:/bin", "MISE_TRUSTED_CONFIG_PATHS=" + dir, "MISE_OFFLINE=1", "MISE_AUTO_INSTALL=false"}
	raw, err := command.Output()
	if err != nil {
		t.Fatalf("mise %v: %v", args, err)
	}
	if override {
		var tools []struct{ Version string }
		if json.Unmarshal(raw, &tools) != nil || len(tools) != 1 || tools[0].Version != "3.13.9" {
			t.Errorf("override did not win: %s", raw)
		}
	} else if strings.TrimSpace(string(raw)) != "local-dev-cli" {
		t.Error("development CLI not selected")
	}
}
