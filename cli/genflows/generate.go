// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/platform"
)

const (
	tagMarker         = "@AUTARK8S_TAG@"
	maxAddedFileLines = 40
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
	Sentences ScenarioSentences `yaml:"sentences"`
	PushCmd   string            `yaml:"push_cmd"`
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
		if err := yaml.Unmarshal(raw, &sc); err != nil {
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

func runScenario(root string, sc Scenario, catalog map[string]ComponentInfo) (Flow, error) {
	tmp, err := os.MkdirTemp("", "autark8s-genflows-*")
	if err != nil {
		return Flow{}, err
	}
	defer os.RemoveAll(tmp)

	repoDir := filepath.Join(tmp, "project")
	if err := os.CopyFS(repoDir, os.DirFS(filepath.Join(root, "examples", "reference"))); err != nil {
		return Flow{}, fmt.Errorf("copy reference project: %w", err)
	}
	// Remove mise.toml so tool.For stays offline on os.Environ() instead of invoking mise env on an untrusted temp path.
	_ = os.Remove(filepath.Join(repoDir, "mise.toml"))

	if err := initGitRepo(repoDir); err != nil {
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

func initGitRepo(dir string) error {
	cmds := [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "autark8s"},
		{"config", "user.email", "noreply@autark8s.org"},
		{"add", "-A"},
		{"commit", "-m", "baseline"},
	}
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

func addedFileExcerpt(dir, relPath string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(relPath)))
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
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

func sanitizeTempPath(s, repoDir, tmp string) string {
	s = strings.ReplaceAll(s, repoDir, "<project>")
	s = strings.ReplaceAll(s, tmp, "<tmp>")
	return s
}
