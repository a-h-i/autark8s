// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/platform"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	tagMarker         = "@AUTARK8S_TAG@"
	maxAddedFileLines = 40
)

var (
	driverNameRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	driverVersionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

// Document is the top-level web-docs/flows.json contract shared with autark8s.org.
type Document struct {
	Version int    `json:"version"`
	Flows   []Flow `json:"flows"`
}

// Flow holds one scenario's rendered four-step output.
type Flow struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Badge   string `json:"badge"`
	Summary string `json:"summary"`
	Cluster string `json:"cluster"`
	Steps   Steps  `json:"steps"`
}

// Steps holds the four ordered steps of a flow.
type Steps struct {
	Command CommandStep `json:"command"`
	Diff    DiffStep    `json:"diff"`
	Push    PushStep    `json:"push"`
	Cluster ClusterStep `json:"cluster"`
}

// CommandStep holds the CLI invocation and verbatim stdout.
type CommandStep struct {
	Sentence string `json:"sentence"`
	Cmd      string `json:"cmd"`
	Stdout   string `json:"stdout"`
}

// DiffStep holds the changed file list and unified diff with bounded added-file excerpts.
type DiffStep struct {
	Sentence string        `json:"sentence"`
	Files    []ChangedFile `json:"files"`
	Patch    string        `json:"patch"`
}

// ChangedFile is one file touched in the scenario's temp repository.
type ChangedFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// PushStep holds the commit-and-push command.
type PushStep struct {
	Sentence string `json:"sentence"`
	Cmd      string `json:"cmd"`
}

// ClusterStep holds the components and Kubernetes resources reconciled by Flux.
type ClusterStep struct {
	Sentence   string          `json:"sentence"`
	Components []ComponentInfo `json:"components"`
	Resources  []ResourceInfo  `json:"resources"`
}

// ComponentInfo describes a newly added component using labels from web-docs/components.yaml.
type ComponentInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Layer string `json:"layer"`
}

// ResourceInfo identifies a Kubernetes resource extracted from platform or starter manifests.
type ResourceInfo struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

// Scenario is one authored YAML file under web-docs/flows/.
type Scenario struct {
	Order     int               `yaml:"order"`
	ID        string            `yaml:"id"`
	Label     string            `yaml:"label"`
	Badge     string            `yaml:"badge"`
	Summary   string            `yaml:"summary"`
	Cluster   string            `yaml:"cluster"`
	Args      []string          `yaml:"args"`
	Setup     ScenarioSetup     `yaml:"setup"`
	Sentences ScenarioSentences `yaml:"sentences"`
	PushCmd   string            `yaml:"push_cmd"`
}

// ScenarioSetup declares offline preparation applied to the temp project before the baseline commit.
type ScenarioSetup struct {
	Drivers   []DriverSpec              `yaml:"drivers"`
	YAMLMerge map[string]map[string]any `yaml:"yaml_merge"`
	Files     map[string]string         `yaml:"files"`
}

// DriverSpec names an in-repo ADI driver to compile into the scenario's PATH.
type DriverSpec struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

// ScenarioSentences holds the one-line copy for each step of a scenario.
type ScenarioSentences struct {
	Command string `yaml:"command"`
	Diff    string `yaml:"diff"`
	Push    string `yaml:"push"`
	Cluster string `yaml:"cluster"`
}

// Generate runs every scenario in <root>/web-docs/flows/ against an isolated copy of examples/reference/.
func Generate(root string) (Document, error) {
	scenarios, err := loadScenarios(filepath.Join(root, "web-docs", "flows"))
	if err != nil {
		return Document{}, err
	}
	catalog, err := loadComponentCatalog(filepath.Join(root, "web-docs", "components.yaml"))
	if err != nil {
		return Document{}, err
	}
	flows := make([]Flow, 0, len(scenarios))
	for _, sc := range scenarios {
		flow, err := runScenario(root, sc, catalog)
		if err != nil {
			return Document{}, fmt.Errorf("scenario %s: %w", sc.ID, err)
		}
		flows = append(flows, flow)
	}
	return Document{Version: 1, Flows: flows}, nil
}

func loadScenarios(dir string) ([]Scenario, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Scenario
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var sc Scenario
		if err := decode(raw, &sc); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if sc.ID == "" || len(sc.Args) == 0 {
			return nil, fmt.Errorf("%s: id and args are required", e.Name())
		}
		out = append(out, sc)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no scenarios found", dir)
	}
	slices.SortFunc(out, func(a, b Scenario) int {
		if a.Order != b.Order {
			return a.Order - b.Order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func runScenario(root string, sc Scenario, catalog componentCatalog) (Flow, error) {
	tmp, err := os.MkdirTemp("", "autark8s-genflows-*")
	if err != nil {
		return Flow{}, err
	}
	defer os.RemoveAll(tmp)

	repoDir := filepath.Join(tmp, "project")
	if err := os.CopyFS(repoDir, os.DirFS(filepath.Join(root, "examples", "reference"))); err != nil {
		return Flow{}, fmt.Errorf("copy reference project: %w", err)
	}
	pins, err := os.ReadFile(filepath.Join(repoDir, "mise.toml"))
	if err != nil {
		return Flow{}, err
	}
	// Remove mise.toml so tool.For stays offline on os.Environ() instead of invoking mise env on an untrusted temp path.
	_ = os.Remove(filepath.Join(repoDir, "mise.toml"))

	if err := runGit(repoDir, []string{"init", "-b", "main"}); err != nil {
		return Flow{}, err
	}
	if err := takeLaterSteps(repoDir, pins); err != nil {
		return Flow{}, fmt.Errorf("update the reference project's files: %w", err)
	}
	if err := applySetup(repoDir, sc.Setup); err != nil {
		return Flow{}, fmt.Errorf("apply setup: %w", err)
	}

	if err := commitBaseline(repoDir); err != nil {
		return Flow{}, err
	}

	prevPlatform, hadPlatform := os.LookupEnv(platform.FolderVar)
	if err := os.Setenv(platform.FolderVar, filepath.Join(root, "kubernetes")); err != nil {
		return Flow{}, err
	}
	defer func() {
		if hadPlatform {
			_ = os.Setenv(platform.FolderVar, prevPlatform)
		} else {
			_ = os.Unsetenv(platform.FolderVar)
		}
	}()

	if len(sc.Setup.Drivers) > 0 {
		binDir := filepath.Join(tmp, "bin")
		if err := buildDrivers(root, binDir, sc.Setup.Drivers); err != nil {
			return Flow{}, err
		}
		prevPath, hadPath := os.LookupEnv("PATH")
		nextPath := binDir
		if prevPath != "" {
			nextPath = binDir + string(os.PathListSeparator) + prevPath
		}
		if err := os.Setenv("PATH", nextPath); err != nil {
			return Flow{}, err
		}
		defer func() {
			if hadPath {
				_ = os.Setenv("PATH", prevPath)
			} else {
				_ = os.Unsetenv("PATH")
			}
		}()
	}

	stdout, err := execCLI(repoDir, sc.Args)
	if err != nil {
		return Flow{}, err
	}

	files, err := gitStatusFiles(repoDir)
	if err != nil {
		return Flow{}, err
	}
	if len(files) == 0 {
		return Flow{}, fmt.Errorf("command produced no changes in %s", sc.Cluster)
	}

	patch, err := buildPatch(repoDir, files)
	if err != nil {
		return Flow{}, err
	}

	comps, resources, err := extractClusterOutcome(root, repoDir, sc.Cluster, files, catalog)
	if err != nil {
		return Flow{}, err
	}

	// Scrub temp paths if any ever appear in output.
	stdout = sanitizeTempPath(stdout, repoDir, tmp)
	patch = sanitizeTempPath(patch, repoDir, tmp)

	return Flow{
		ID:      sc.ID,
		Label:   sc.Label,
		Badge:   sc.Badge,
		Summary: sc.Summary,
		Cluster: sc.Cluster,
		Steps: Steps{
			Command: CommandStep{
				Sentence: sc.Sentences.Command,
				Cmd:      "autark8s " + strings.Join(sc.Args, " "),
				Stdout:   strings.TrimRight(stdout, "\n"),
			},
			Diff: DiffStep{
				Sentence: sc.Sentences.Diff,
				Files:    files,
				Patch:    strings.TrimRight(patch, "\n"),
			},
			Push: PushStep{
				Sentence: sc.Sentences.Push,
				Cmd:      sc.PushCmd,
			},
			Cluster: ClusterStep{
				Sentence:   sc.Sentences.Cluster,
				Components: comps,
				Resources:  resources,
			},
		},
	}, nil
}

var pinnedRelease = regexp.MustCompile(`(?s)\[tools\.autark8s\]\n[^\[]*?version = "v?(\d+\.\d+\.\d+(?:-rc\.\d+)?)"`)

// takeLaterSteps runs the update steps of the versions after the reference project's release on its files: the project moves
// only once a release is out, and the CLI here is ahead of it.
func takeLaterSteps(repoDir string, pins []byte) error {
	snapshots := update.Registered()
	at, later, err := laterVersions(pins, slices.Collect(maps.Keys(snapshots)))
	if err != nil {
		return err
	}
	for _, tag := range later {
		for _, step := range snapshots[tag].Steps {
			if _, err := step.Apply(update.Env{Root: repoDir, Version: tag, From: at, Out: io.Discard}); err != nil {
				return fmt.Errorf("%s: %w", tag, err)
			}
		}
		at = tag
	}
	return nil
}

// laterVersions returns the release the pins name, and those of tags after it, oldest first.
func laterVersions(pins []byte, tags []string) (string, []string, error) {
	m := pinnedRelease.FindSubmatch(pins)
	if m == nil {
		return "", nil, errors.New("no release of autark8s in the reference project's mise.toml")
	}
	at := "v" + string(m[1])
	var later []string
	for _, tag := range tags {
		if compareTags(tag, at) > 0 {
			later = append(later, tag)
		}
	}
	slices.SortFunc(later, compareTags)
	return at, later, nil
}

// compareTags orders release tags by their numbers, a candidate before its release.
func compareTags(a, b string) int {
	x, xSuffix, _ := release.ParseTag(a)
	y, ySuffix, _ := release.ParseTag(b)
	if c := slices.Compare(x[:], y[:]); c != 0 {
		return c
	}
	switch {
	case (xSuffix == "") == (ySuffix == ""):
		return 0
	case xSuffix == "":
		return 1
	}
	return -1
}

func execCLI(repoDir string, args []string) (string, error) {
	c := cmd.New(tagMarker)
	var out, errBuf bytes.Buffer
	c.SetOut(&out)
	c.SetErr(&errBuf)
	fullArgs := append([]string{"--project", repoDir}, args...)
	c.SetArgs(fullArgs)
	if err := c.Execute(); err != nil {
		detail := strings.TrimSpace(errBuf.String())
		if detail != "" {
			return "", fmt.Errorf("autark8s %s failed: %w (%s)", strings.Join(args, " "), err, detail)
		}
		return "", fmt.Errorf("autark8s %s failed: %w", strings.Join(args, " "), err)
	}
	return out.String(), nil
}

func commitBaseline(dir string) error {
	return runGit(dir,
		[]string{"config", "user.name", "autark8s"},
		[]string{"config", "user.email", "noreply@autark8s.org"},
		[]string{"add", "-A"},
		[]string{"commit", "-m", "baseline"},
	)
}

func runGit(dir string, cmds ...[]string) error {
	for _, args := range cmds {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func gitStatusFiles(dir string) ([]ChangedFile, error) {
	c := exec.Command("git", "status", "--porcelain", "-uall")
	c.Dir = dir
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	var files []ChangedFile
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		code := strings.TrimSpace(line[:2])
		path := filepath.ToSlash(strings.TrimSpace(line[3:]))
		status := code
		if code == "??" {
			status = "A"
		} else if len(code) > 1 {
			status = string(code[len(code)-1])
		}
		files = append(files, ChangedFile{Path: path, Status: status})
	}
	slices.SortFunc(files, func(a, b ChangedFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return files, nil
}

func buildPatch(dir string, files []ChangedFile) (string, error) {
	var parts []string
	diffCmd := exec.Command("git", "diff")
	diffCmd.Dir = dir
	diffOut, err := diffCmd.Output()
	if err != nil {
		return "", fmt.Errorf("git diff: %w", err)
	}
	if s := strings.TrimRight(string(diffOut), "\n"); s != "" {
		parts = append(parts, s)
	}
	for _, f := range files {
		if f.Status != "A" {
			continue
		}
		excerpt, err := addedFileExcerpt(dir, f.Path)
		if err != nil {
			return "", err
		}
		parts = append(parts, excerpt)
	}
	return strings.Join(parts, "\n\n"), nil
}

func isSOPSFile(relPath string) bool {
	base := filepath.Base(relPath)
	if base == ".sops.yaml" || base == ".sops.yml" {
		return false
	}
	return strings.HasSuffix(base, ".sops.yaml") || strings.HasSuffix(base, ".sops.yml")
}

func addedFileExcerpt(dir, relPath string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(relPath)))
	if err != nil {
		return "", err
	}
	text := string(raw)
	if isSOPSFile(relPath) {
		text, err = formatSOPSExcerpt(raw)
		if err != nil {
			return "", fmt.Errorf("%s: %w", relPath, err)
		}
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	shown := lines
	omitted := 0
	if len(lines) > maxAddedFileLines {
		shown = lines[:maxAddedFileLines]
		omitted = len(lines) - maxAddedFileLines
	}
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", relPath, relPath)
	b.WriteString("new file mode 100644\n")
	b.WriteString("--- /dev/null\n")
	fmt.Fprintf(&b, "+++ b/%s\n", relPath)
	fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(shown))
	for _, l := range shown {
		b.WriteByte('+')
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if omitted > 0 {
		fmt.Fprintf(&b, "+# ... (%d more lines omitted)\n", omitted)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func safeRelPath(rel string) error {
	if rel == "" || rel == "." || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return fmt.Errorf("invalid relative path %q", rel)
	}
	return nil
}

func applySetup(repoDir string, setup ScenarioSetup) error {
	for _, rel := range slices.Sorted(maps.Keys(setup.YAMLMerge)) {
		if err := safeRelPath(rel); err != nil {
			return err
		}
		target := filepath.Join(repoDir, filepath.FromSlash(rel))
		raw, err := os.ReadFile(target)
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		doc := map[string]any{}
		if err := decode(raw, &doc); err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		if doc == nil {
			doc = map[string]any{}
		}
		for k, v := range setup.YAMLMerge[rel] {
			doc[k] = v
		}
		out, err := yamledit.Marshal(doc)
		if err != nil {
			return fmt.Errorf("encode %s: %w", rel, err)
		}
		if err := os.WriteFile(target, out, 0o644); err != nil {
			return err
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(setup.Files)) {
		if err := safeRelPath(rel); err != nil {
			return err
		}
		target := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(setup.Files[rel]), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func buildDrivers(root, binDir string, drivers []DriverSpec) error {
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	for _, d := range drivers {
		if !driverNameRe.MatchString(d.Name) {
			return fmt.Errorf("invalid driver name %q", d.Name)
		}
		if !driverVersionRe.MatchString(d.Version) {
			return fmt.Errorf("invalid driver version %q for %s", d.Version, d.Name)
		}
		driverDir := filepath.Join(root, "adi", "drivers", d.Name)
		binName := "autark8s-dns-" + d.Name
		outPath := filepath.Join(binDir, binName)
		c := exec.Command("go", "build", "-C", driverDir, "-ldflags", "-X main.version="+d.Version, "-o", outPath, "./cmd/"+binName)
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("build driver %s: %w: %s", d.Name, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// formatSOPSExcerpt verifies a SOPS-encrypted YAML file and emits a deterministic excerpt without volatile ciphertext.
func formatSOPSExcerpt(raw []byte) (string, error) {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return "", err
	}
	if len(file.Docs()) > 1 {
		return "", fmt.Errorf("expected one YAML document")
	}
	root := file.Docs()[0]
	if len(root.Keys()) == 0 {
		return "", fmt.Errorf("expected a YAML mapping")
	}
	sops := root.Get("sops")
	if len(sops.Keys()) == 0 {
		return "", fmt.Errorf("missing sops metadata block")
	}
	sops.Remove()
	if redactSOPSEncrypted(root) == 0 {
		return "", fmt.Errorf("no SOPS-encrypted values found")
	}
	out, err := file.Bytes()
	if err != nil {
		return "", err
	}
	return string(out) + "# sops metadata omitted (encrypted with age recipients from .sops.yaml)\n", nil
}

func redactSOPSEncrypted(n *yamledit.Node) int {
	if text, _ := n.Text(); strings.HasPrefix(text, "ENC[") && strings.HasSuffix(text, "]") {
		n.Set("ENC[AES256_GCM,...]")
		return 1
	}
	count := 0
	for _, key := range n.Keys() {
		count += redactSOPSEncrypted(n.Get(key))
	}
	for _, item := range n.Items() {
		count += redactSOPSEncrypted(item)
	}
	return count
}

func sanitizeTempPath(s, repoDir, tmp string) string {
	s = strings.ReplaceAll(s, repoDir, "<project>")
	s = strings.ReplaceAll(s, tmp, "<tmp>")
	return s
}
