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
	"github.com/a-h-i/autark8s/cli/internal/project"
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

// archiveMise is the project's mise configuration as mise reads it: mise.toml over the pins file it includes.
func archiveMise(t *testing.T, root string) map[string]any {
	t.Helper()
	var config, pins map[string]any
	if err := toml.Unmarshal([]byte(read(t, root, "mise.toml")), &config); err != nil {
		t.Fatal(err)
	}
	includes, _ := config["include"].([]any)
	at := slices.Index(includes, any(project.PinsPath))
	if at < 0 {
		return config
	}
	if config["include"] = slices.Delete(includes, at, at+1); len(includes) == 1 {
		delete(config, "include")
	}
	if err := toml.Unmarshal([]byte(read(t, root, project.PinsPath)), &pins); err != nil {
		t.Fatal(err)
	}
	tools, _ := config["tools"].(map[string]any)
	if tools == nil {
		tools = map[string]any{}
		config["tools"] = tools
	}
	for tool, pin := range pins["tools"].(map[string]any) {
		if _, own := tools[tool]; !own {
			tools[tool] = pin
		}
	}
	if _, own := config["min_version"]; !own {
		config["min_version"] = pins["min_version"]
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
			requireEmbeddedTools(t, config)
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
			archiveMiseControl(t, root, true)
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
			requireEmbeddedTools(t, config)
			env, _ := config["env"].(map[string]any)
			platform, _ := env["AUTARK8S_PLATFORM"].(string)
			resolved, err := filepath.EvalSymlinks(filepath.Join(dest, strings.TrimPrefix(platform, "{{config_root}}/")))
			if !strings.HasPrefix(platform, "{{config_root}}/") || err != nil || resolved != filepath.Join(repo, "kubernetes") {
				t.Errorf("invalid local platform %s: %v", platform, err)
			}
			if _, ok := config["tools"].(map[string]any)["autark8s"]; ok {
				t.Error("dev CLI shadowed by release pin")
			}
			archiveMiseControl(t, dest, false)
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
			if err == nil || !strings.Contains(err.Error(), "checkout") || strings.Contains(err.Error(), "unknown flag") {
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
	applyStarterExpectation(t, config, tag)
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
	if starter["include"] != nil || !reflect.DeepEqual(got["include"], []any{"./shared.toml"}) || !reflect.DeepEqual(starter["tools"].(map[string]any)["autark8s"], got["tools"].(map[string]any)["autark8s"]) || !reflect.DeepEqual(starter["tool_alias"].(map[string]any)["autark8s"], got["tool_alias"].(map[string]any)["autark8s"]) {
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
			tools := config["tools"].(map[string]any)
			tools["python"] = "3.10.1"
			tools["prettier"] = "2.8.8"
			tools["pipx:ansible-core"] = "2.17.0"
			if loki, ok := tools["github:grafana/loki"].(map[string]any); ok {
				loki["version"] = "v2.9.0"
			}
			tools["my-local-tool"] = map[string]any{"version": "1.0.0", "bin": "private-tool"}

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
			applyStarterExpectation(t, want, tag)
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

func archiveMiseControl(t *testing.T, project string, releaseBuild bool) {
	t.Helper()
	mise, err := exec.LookPath("mise")
	if err != nil {
		t.Skip("mise not installed")
	}
	dir := t.TempDir()
	input := read(t, project, "mise.toml")
	if archiveMise(t, project)["include"] != nil {
		return
	}
	write(t, dir, "mise.toml", input)
	write(t, dir, ".mise/autark8s.toml", read(t, project, ".mise/autark8s.toml"))
	if err := os.WriteFile(filepath.Join(dir, "autark8s"), []byte("#!/bin/sh\necho local-dev-cli\n"), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"exec", "--", "autark8s", "--version"}
	if releaseBuild {
		args = []string{"ls", "--current", "--json", "python"}
	}
	command := exec.Command(mise, args...)
	command.Dir = dir
	command.Env = []string{"HOME=" + dir, "PATH=" + dir + ":/usr/bin:/bin", "MISE_TRUSTED_CONFIG_PATHS=" + dir, "MISE_OFFLINE=1", "MISE_AUTO_INSTALL=false"}
	raw, err := command.Output()
	if err != nil {
		t.Fatalf("mise %v: %v", args, err)
	}
	if releaseBuild {
		var tools []struct{ Version string }
		expected := archiveMise(t, project)["tools"].(map[string]any)["python"]
		if table, ok := expected.(map[string]any); ok {
			expected = table["version"]
		}
		if json.Unmarshal(raw, &tools) != nil || len(tools) != 1 || tools[0].Version != expected {
			t.Errorf("mise did not resolve embedded Python: %s", raw)
		}
	} else if strings.TrimSpace(string(raw)) != "local-dev-cli" {
		t.Error("development CLI not selected")
	}
}

func requireEmbeddedTools(t *testing.T, config map[string]any) {
	t.Helper()
	if _, present := config["include"]; present {
		t.Errorf("starter still depends on an external include: %v", config["include"])
	}
	tools := config["tools"].(map[string]any)
	for _, key := range strings.Fields("python uv pipx:ansible-core opentofu talosctl sops age yq aqua:santhosh-tekuri/jsonschema gitleaks editorconfig-checker cosign flux2 kubectl kubelogin helm kustomize kubeconform flux-operator aqua:grafana/alloy aqua:prometheus/prometheus aqua:prometheus/alertmanager prettier") {
		v := tools[key]
		if table, ok := v.(map[string]any); ok {
			v = table["version"]
		}
		if pin, ok := v.(string); !ok || pin == "" || pin == "latest" {
			t.Errorf("missing explicit starter pin for %s", key)
		}
	}
	loki, _ := tools["github:grafana/loki"].(map[string]any)
	platforms, _ := loki["platforms"].(map[string]any)
	version, _ := loki["version"].(string)
	if version == "" || loki["bin"] != "lokitool" || len(platforms) != 6 {
		t.Error("missing Loki version, executable or platform mappings")
	}
	for _, key := range []string{"go", "bats", "pipx:ansible-lint", "shfmt", "actionlint"} {
		if _, ok := tools[key]; ok {
			t.Errorf("developer dependency %s leaked into starter", key)
		}
	}
}

func applyStarterExpectation(t *testing.T, config map[string]any, tag string) {
	t.Helper()
	fresh := t.TempDir()
	if _, err := archiveCommand(t, tag, "init", fresh); err != nil {
		t.Fatal(err)
	}
	starter := archiveMise(t, fresh)
	config["include"] = []any{"./shared.toml"}
	delete(config["tool_alias"].(map[string]any), "autark8s-tools")
	tools := config["tools"].(map[string]any)
	delete(tools, "autark8s-tools")
	for key, definition := range starter["tools"].(map[string]any) {
		if _, own := tools[key]; !own || key == "autark8s" {
			tools[key] = definition
		}
	}
	if _, own := config["min_version"]; !own {
		config["min_version"] = starter["min_version"]
	}
	config["settings"].(map[string]any)["minimum_release_age_excludes"] = []any{"autark8s-tools-local", "autark8s", "other"}
}

func TestArchiveAcceptanceAdopterInclude(t *testing.T) {
	const from = "v0.2.0-rc.3"
	root := archiveProject(t, from, false, true)
	config := archiveMise(t, root)
	config["include"] = []any{"./shared.toml", archiveRepo + "mise/adopter.toml?ref=" + from}
	delete(config["tool_alias"].(map[string]any), "autark8s-tools")
	delete(config["tools"].(map[string]any), "autark8s-tools")
	config["settings"].(map[string]any)["minimum_release_age_excludes"] = []any{"autark8s-tools-local", "autark8s", "other"}
	raw, err := toml.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "mise.toml", "# local override\n"+string(raw))
	git(t, root, "commit", "-qam", "adopter include fixture")
	archiveUpgrade(t, root, from, "v0.2.0", false)
}

func TestArchiveAcceptanceStandaloneUpdate(t *testing.T) {
	const from, target = "v0.2.0", "v0.2.1"
	root := archiveProject(t, from, false, true)
	fresh := t.TempDir()
	if _, err := archiveCommand(t, target, "init", fresh); err != nil {
		t.Fatal(err)
	}
	expected := archiveMise(t, fresh)["tools"].(map[string]any)
	source := t.TempDir()
	if _, err := archiveCommand(t, from, "init", source); err != nil {
		t.Fatal(err)
	}
	config := archiveMise(t, source)
	delete(config, "include")
	tools := config["tools"].(map[string]any)
	tools["autark8s-tools-local"] = "1.2.3"
	tools["prettier"] = "2.8.8"
	tools["python"] = "3.10.1"
	raw, err := toml.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "mise.toml", string(raw))
	git(t, root, "commit", "-qam", "standalone pins")
	options := update.Options{Releases: releases(from, target), Snapshots: update.Registered()}
	locked := false
	options.Run = func(dir, name string, args ...string) error {
		if dir != root || name != "mise" || !slices.Equal(args, []string{"lock"}) {
			return errors.New("unexpected command")
		}
		got := archiveMise(t, dir)
		if _, ok := got["include"]; ok {
			t.Error("introduced a platform include")
		}
		actual := got["tools"].(map[string]any)
		if actual["autark8s-tools-local"] != "1.2.3" {
			t.Error("dropped local tool")
		}
		for key, want := range expected {
			if own, held := map[string]string{"prettier": "2.8.8", "python": "3.10.1"}[key]; held {
				want = own
			}
			if !reflect.DeepEqual(actual[key], want) {
				t.Errorf("wrong definition for %s", key)
			}
		}
		locked = true
		write(t, dir, "mise.lock", "standalone\n")
		return nil
	}
	if res, err := runUpdate(t, root, options); err != nil {
		t.Fatalf("update: %v %s", err, res.out)
	}
	if !locked || git(t, root, "show", "HEAD:mise.lock") != "standalone" {
		t.Error("missing standalone lock")
	}
}
