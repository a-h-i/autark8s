// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package doctor says whether a workstation is ready for a role on a project, and fixes what it can without root: the
// project's tools, through mise, and mise.lock when it is missing.
package doctor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Role is what the workstation is for: Repo edits the project and runs its checks; Admin also decrypts secrets and
// reaches the hosts and clusters.
type Role string

const (
	Repo  Role = "repo"
	Admin Role = "admin"
)

// Line is one finding: what holds or not, and for one that doesn't, the command that fixes it, or the page that says how.
type Line struct {
	OK   bool
	What string
	Fix  string
}

// Group is the findings of one role.
type Group struct {
	Title string
	Lines []Line
}

// Failed counts the findings that don't hold.
func Failed(groups []Group) int {
	n := 0
	for _, g := range groups {
		for _, l := range g.Lines {
			if !l.OK {
				n++
			}
		}
	}
	return n
}

var (
	goos = runtime.GOOS
	// osRelease is the file that names a Linux distribution.
	osRelease = "/etc/os-release"
)

// Doctor examines the workstation for the project at Env's root. Env is the workstation's own, not the project's mise
// environment, which mise refuses when it is older than the project needs.
type Doctor struct {
	Env tool.Env
}

// Diagnose reports on the role, and on the roles it includes. It changes nothing.
func (d Doctor) Diagnose(ctx context.Context, role Role) []Group {
	groups := []Group{{Title: "repo: edit the project and run autark8s check", Lines: d.repo(ctx)}}
	if role == Admin {
		groups = append(groups, Group{Title: "admin: decrypt secrets, and reach the hosts and clusters", Lines: d.admin(ctx)})
	}
	return groups
}

// tooOld is mise's error when the project's min_version is newer than it.
var tooOld = regexp.MustCompile(`mise version (\S+) is required, but you are using (\S+)`)

func (d Doctor) repo(ctx context.Context) []Line {
	lines := []Line{d.bash(ctx)}
	tools, err := d.tools(ctx)
	if m := tooOld.FindStringSubmatch(errText(err)); m != nil {
		lines = append(lines, Line{What: fmt.Sprintf("mise %s is older than the %s the project's tools need", m[2], m[1]), Fix: "autark8s doctor --fix, which runs mise self-update"})
	} else if err != nil || len(tools) == 0 {
		lines = append(lines, Line{What: "mise lists the tools in mise.toml: " + errText(err), Fix: "install mise: https://mise.jdx.dev/installing-mise.html, then mise trust"})
	} else {
		for _, t := range tools {
			lines = append(lines, t.line())
		}
	}
	_, err = os.Stat(filepath.Join(d.Env.Root(), "mise.lock"))
	lines = append(lines, Line{OK: err == nil, What: "mise.lock exists", Fix: "autark8s doctor --fix, which runs mise lock"})
	_, err = d.Env.Output(ctx, nil, "git", "-C", d.Env.Root(), "remote", "get-url", "origin")
	lines = append(lines, Line{OK: err == nil, What: "git remote origin is set (Flux pulls from it)", Fix: "autark8s repo set <url>"})
	return lines
}

func (d Doctor) bash(ctx context.Context) Line {
	_, err := d.Env.Output(ctx, nil, "bash", "-c", "((BASH_VERSINFO[0] >= 5))")
	fix := "install bash 5 or later"
	if goos == "darwin" {
		fix = "brew install bash, and put Homebrew's bin first on PATH (brew shellenv)"
	}
	return Line{OK: err == nil, What: "bash on PATH is 5 or later", Fix: fix}
}

// miseTool is one tool of the project as mise resolves it: a fuzzy pin such as 1.9 resolves to the version mise uses.
type miseTool struct {
	Name      string
	Version   string `json:"version"`
	Requested string `json:"requested_version"`
	Installed bool   `json:"installed"`
}

// line says whether the tool is installed at the version mise resolves.
func (t miseTool) line() Line {
	if t.Installed {
		return Line{OK: true, What: t.Name + " " + t.Version}
	}
	return Line{What: fmt.Sprintf("%s %s is not installed", t.Name, t.Requested), Fix: "autark8s doctor --fix, which runs mise install --locked; after changing a pin, run mise lock first"}
}

// tools are the project's tools as mise resolves them, by name.
func (d Doctor) tools(ctx context.Context) ([]miseTool, error) {
	raw, err := d.mise(ctx, "ls", "--local", "--current", "--json")
	if err != nil {
		return nil, err
	}
	var byName map[string][]miseTool
	if err := json.Unmarshal([]byte(raw), &byName); err != nil {
		return nil, fmt.Errorf("read mise ls --json: %w", err)
	}
	var tools []miseTool
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		for _, t := range byName[name] {
			t.Name = name
			tools = append(tools, t)
		}
	}
	return tools, nil
}

func (d Doctor) admin(ctx context.Context) []Line {
	key := d.ageKey()
	_, err := os.Stat(key)
	lines := []Line{{OK: err == nil, What: "admin age key at " + key, Fix: d.ageKeyFix()}}
	switch where, toMake, err := runtimedir.Where(ctx, d.Env); {
	case err != nil:
		lines = append(lines, Line{What: "decrypted files go in memory: " + err.Error(), Fix: "use a session whose XDG_RUNTIME_DIR is /run/user/<uid> on tmpfs, as systemd makes it"})
	case toMake:
		lines = append(lines, Line{OK: true, What: "decrypted files go to " + where + ", a RAM disk the first command that decrypts a file makes"})
	default:
		lines = append(lines, Line{OK: true, What: "decrypted files go to " + where})
	}
	for _, t := range []struct{ tool, why, dnf, apt string }{
		{"xorriso", "OpenTofu builds config ISOs with it", "xorriso", "xorriso"},
		{"ssh-keygen", "the install playbook reads keys with it", "openssh-clients", "openssh-client"},
		{"ssh-keyscan", "autark8s repo set and repo host-keys fetch a Git host's keys with it", "openssh-clients", "openssh-client"},
	} {
		_, err := exec.LookPath(d.Env.Path(t.tool))
		lines = append(lines, Line{OK: err == nil, What: fmt.Sprintf("%s is installed (%s)", t.tool, t.why), Fix: d.install(t.tool, t.dnf, t.apt)})
	}
	return lines
}

// install is the command that installs a system package: Homebrew's on macOS, else the distribution's.
func (d Doctor) install(tool, dnf, apt string) string {
	if goos == "darwin" {
		return "brew install " + tool
	}
	switch distribution() {
	case "fedora":
		return "sudo dnf install -y " + dnf
	case "debian":
		return "sudo apt install -y " + apt
	}
	return "install " + tool + " with your distribution's package manager"
}

// distribution is fedora for Fedora and its kin, debian for Debian and Ubuntu, else "".
func distribution() string {
	f, err := os.Open(osRelease)
	if err != nil {
		return ""
	}
	defer f.Close()
	var ids []string
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		key, value, _ := strings.Cut(scan.Text(), "=")
		if key == "ID" || key == "ID_LIKE" {
			ids = append(ids, strings.Fields(strings.Trim(value, `"`))...)
		}
	}
	for _, id := range ids {
		switch id {
		case "fedora", "rhel", "centos":
			return "fedora"
		case "debian", "ubuntu":
			return "debian"
		}
	}
	return ""
}

// ageKey is where sops looks for the admin's age key.
func (d Doctor) ageKey() string {
	if f := d.Env.Get("SOPS_AGE_KEY_FILE"); f != "" {
		return f
	}
	config := d.Env.Get("XDG_CONFIG_HOME")
	switch {
	case config != "":
	case goos == "darwin":
		config = filepath.Join(d.Env.Get("HOME"), "Library", "Application Support")
	default:
		config = filepath.Join(d.Env.Get("HOME"), ".config")
	}
	return filepath.Join(config, "sops", "age", "keys.txt")
}

// ageKeyFix says how to give sops the admin's age key when there is none at ageKey.
func (d Doctor) ageKeyFix() string {
	const makeOne = "make it as https://autark8s.org/docs/latest/runbooks/set-up-a-workstation/ says (4. Your age key)"
	if d.Env.Get("SOPS_AGE_KEY_FILE") != "" {
		return "correct or unset SOPS_AGE_KEY_FILE, which names this path; if you have no key yet, " + makeOne
	}
	if goos == "darwin" {
		if _, err := os.Stat(filepath.Join(d.Env.Get("HOME"), ".config", "sops", "age", "keys.txt")); err == nil {
			return "sops doesn't read your key in ~/.config on macOS: add `export SOPS_AGE_KEY_FILE=~/.config/sops/age/keys.txt` to your shell's profile, and open a new terminal"
		}
	}
	return makeOne
}

// Fix runs what fixes the workstation's tools: mise self-update when mise is too old for the project, mise lock when
// mise.lock is missing, with uv installed first, and mise install --locked for the project's tools. It shows what it runs on out.
func (d Doctor) Fix(ctx context.Context, out io.Writer) error {
	if os.Geteuid() == 0 {
		return errors.New("--fix installs your own tools: run it as your own user, not as root")
	}
	if _, err := d.tools(ctx); tooOld.MatchString(errText(err)) {
		if err := d.run(ctx, out, "mise", "self-update", "--yes"); err != nil {
			return fmt.Errorf("mise self-update: %w: update mise the way you installed it", err)
		}
	}
	if _, err := os.Stat(filepath.Join(d.Env.Root(), "mise.lock")); errors.Is(err, os.ErrNotExist) {
		if err := d.lock(ctx, out); err != nil {
			return err
		}
	}
	tools, err := d.tools(ctx)
	if err != nil {
		return fmt.Errorf("mise ls: %s", errText(err))
	}
	args := []string{"install", "--locked"}
	for _, t := range tools {
		args = append(args, t.Name+"@"+t.Requested)
	}
	if len(args) == 2 {
		return nil
	}
	return d.run(ctx, out, "mise", args...)
}

// lock writes mise.lock. mise lock resolves a Python tool's dependencies with the project's uv, which it doesn't install.
func (d Doctor) lock(ctx context.Context, out io.Writer) error {
	tools, err := d.tools(ctx)
	if err != nil {
		return fmt.Errorf("mise ls: %s", errText(err))
	}
	for _, t := range tools {
		if t.Name == "uv" && !t.Installed {
			if err := d.run(ctx, out, "mise", "install", "uv@"+t.Requested); err != nil {
				return err
			}
		}
	}
	return d.run(ctx, out, "mise", "lock")
}

// mise runs mise in the project and returns what it printed.
func (d Doctor) mise(ctx context.Context, args ...string) (string, error) {
	raw, err := d.Env.Output(ctx, nil, "mise", args...)
	return string(raw), err
}

// run runs a fix where the person sees it.
func (d Doctor) run(ctx context.Context, out io.Writer, name string, args ...string) error {
	fmt.Fprintf(out, "run: %s %s\n", name, strings.Join(args, " "))
	cmd := d.Env.Command(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
