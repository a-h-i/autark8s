// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// repo_block.go holds the step that moves the repository's URL from kubernetes/settings/repo-vars.yaml into autark8s.yaml.

package update

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// RepoBlock moves REPO_SYNC_URL of kubernetes/settings/repo-vars.yaml to repo.url of autark8s.yaml, and writes repo-vars.yaml as
// v0.2.0 renders it. The IMAGE_AUTOMATION_ keys move to image-automation-vars.yaml beside it, with a REPO_URL the render would
// change as IMAGE_AUTOMATION_REPO_URL. A file whose URL or other keys v0.2.0 has no place for is named, and keeps those.
type RepoBlock struct{}

const (
	settingsFolder      = "kubernetes/settings/"
	repoVarsFile        = settingsFolder + "repo-vars.yaml"
	imageAutomationFile = settingsFolder + "image-automation-vars.yaml"
	imageAutomationURL  = "IMAGE_AUTOMATION_REPO_URL"
)

// syncURL is a URL v0.2.0 takes as repo.url: its host and its path are what the HTTPS URL is made of.
var syncURL = regexp.MustCompile(`^(?:ssh://(?:[A-Za-z0-9._-]+@)?|https://)([a-z0-9][a-z0-9.-]*|\[[0-9a-f:]+\])(?::[0-9]+)?((?:/[A-Za-z0-9._~+-]+)+)$`)

// scpURL is a sync URL in the form git takes and Flux doesn't: git@host:path.
var scpURL = regexp.MustCompile(`^(?:[^@/:]+@)?([^/:]+):/?([^/].*)$`)

// httpsURL is the HTTPS form v0.2.0 makes of a sync URL, or of one it doesn't take, when that can be told; else it is empty.
func httpsURL(url string) string {
	if strings.HasPrefix(url, "https://") {
		return url
	}
	host, path := "", ""
	if m := syncURL.FindStringSubmatch(url); m != nil {
		host, path = m[1], m[2]
	} else if m := scpURL.FindStringSubmatch(url); m != nil && !strings.Contains(url, "://") {
		host, path = m[1], "/"+m[2]
	} else {
		return ""
	}
	return "https://" + host + strings.TrimSuffix(path, ".git") + ".git"
}

// Apply moves the keys and returns the files it wrote, or nothing when there is nothing to move.
func (RepoBlock) Apply(env Env) ([]string, error) {
	settings, err := yamledit.Read(filepath.Join(env.Root, repoVarsFile))
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var vars struct {
		Data map[string]string `yaml:"data"`
	}
	if err := yamledit.DecodeNode(settings[0], &vars); err != nil {
		return nil, fmt.Errorf("%s: %w", repoVarsFile, err)
	}
	docs, err := yamledit.Read(filepath.Join(env.Root, projectFile))
	if err != nil {
		return nil, err
	}
	url := vars.Data["REPO_SYNC_URL"]
	if url == "" || len(docs[0].Content) > 0 && yamledit.Get(docs[0].Content[0], "repo") != nil {
		return nil, nil
	}
	derived := httpsURL(url)
	automation, others := map[string]string{}, []string{}
	for key, value := range vars.Data {
		switch {
		case strings.HasPrefix(key, "IMAGE_AUTOMATION_"):
			automation[key] = value
		case key != "REPO_URL" && key != "REPO_SYNC_URL":
			others = append(others, key)
		}
	}
	slices.Sort(others)
	moved := slices.Collect(maps.Keys(automation))
	sameRepo := strings.TrimSuffix(vars.Data["REPO_URL"], ".git") == strings.TrimSuffix(derived, ".git")
	if _, set := automation[imageAutomationURL]; !set && vars.Data["REPO_URL"] != "" && !sameRepo {
		automation[imageAutomationURL] = vars.Data["REPO_URL"]
	}
	var changed []string
	if len(automation) > 0 {
		if changed, err = writeAutomation(env.Root, automation); err != nil {
			return changed, err
		}
	}

	var why string
	if !syncURL.MatchString(url) {
		why = "its REPO_SYNC_URL is not ssh://<user>@<host>[:<port>]/<path> or https://<host>[:<port>]/<path>"
	} else if len(others) > 0 {
		why = "move " + strings.Join(others, ", ") + " to another settings file"
	}
	if why != "" {
		fmt.Fprintf(env.Out, "kept %s: %s; then run `autark8s repo set <url>`, which writes the file from repo.url in %s\n", repoVarsFile, why, projectFile)
		if len(moved) == 0 {
			return changed, nil
		}
		return append(changed, repoVarsFile), removeVars(filepath.Join(env.Root, repoVarsFile), moved)
	}
	changed = append(changed, projectFile)
	if err := addRepo(env.Root, url); err != nil {
		return changed, err
	}
	rendered := clusterSyncHeader + projectFile + ". Don't edit.\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: repo-vars\n  namespace: flux-system\n" +
		"data:\n  REPO_URL: " + derived + "\n  REPO_SYNC_URL: " + url + "\n"
	changed = append(changed, repoVarsFile)
	if err := os.WriteFile(filepath.Join(env.Root, repoVarsFile), []byte(rendered), 0o644); err != nil {
		return changed, err
	}
	fmt.Fprintf(env.Out, "wrote %s anew from repo.url in %s: what was added by hand is not kept; the earlier text is in git only if it was committed\n", repoVarsFile, projectFile)
	return changed, nil
}

// writeAutomation writes the image automation's settings and lists the file in the settings' kustomization.
func writeAutomation(root string, vars map[string]string) ([]string, error) {
	text, err := yamledit.Marshal(struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Metadata   struct {
			Name      string `yaml:"name"`
			Namespace string `yaml:"namespace"`
		} `yaml:"metadata"`
		Data map[string]string `yaml:"data"`
	}{"v1", "ConfigMap", struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	}{"image-automation-vars", "flux-system"}, vars})
	if err != nil {
		return nil, err
	}
	changed, err := AddFile{Path: imageAutomationFile, Content: "# The image automation's own settings (infra:image-automation); every cluster that runs it reads them.\n" + string(text)}.Apply(Env{Root: root})
	if err != nil {
		return changed, err
	}
	if len(changed) == 0 {
		if holds(filepath.Join(root, imageAutomationFile), vars) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s exists already: move the IMAGE_AUTOMATION_ keys of %s into it", imageAutomationFile, repoVarsFile)
	}
	list := settingsFolder + "kustomization.yaml"
	if _, err := kustomization.Add(filepath.Join(root, list), []kustomization.Entry{{List: "resources", Value: filepath.Base(imageAutomationFile)}}); err != nil {
		return append(changed, list), err
	}
	return append(changed, list), nil
}

// addRepo adds repo.url to the project file.
func addRepo(root, url string) error {
	return yamledit.Edit(filepath.Join(root, projectFile), func(docs []*yaml.Node) (bool, error) {
		if len(docs[0].Content) == 0 {
			docs[0].Content = []*yaml.Node{{Kind: yaml.MappingNode}}
		}
		settings := docs[0].Content[0]
		if settings.Kind != yaml.MappingNode {
			return false, fmt.Errorf("%s: cannot add repo: not inside a mapping", projectFile)
		}
		repo := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "url"}, {Kind: yaml.ScalarNode, Value: url}}}
		settings.Content = append(settings.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "repo"}, repo)
		return true, nil
	})
}

// holds says whether the ConfigMap in file has every one of vars.
func holds(file string, vars map[string]string) bool {
	docs, err := yamledit.Read(file)
	var m struct {
		Data map[string]string `yaml:"data"`
	}
	if err != nil || docs[0].Decode(&m) != nil {
		return false
	}
	for key, value := range vars {
		if got, ok := m.Data[key]; !ok || got != value {
			return false
		}
	}
	return true
}

// removeVars takes the keys out of the ConfigMap in file.
func removeVars(file string, keys []string) error {
	return yamledit.Edit(file, func(docs []*yaml.Node) (bool, error) {
		data := yamledit.Get(docs[0].Content[0], "data")
		for i := len(data.Content) - 2; i >= 0; i -= 2 {
			if slices.Contains(keys, data.Content[i].Value) {
				data.Content = slices.Delete(data.Content, i, i+2)
			}
		}
		return true, nil
	})
}
