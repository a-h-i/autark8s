// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// repo_block.go holds the step that moves the repository's URL from kubernetes/settings/repo-vars.yaml into autark8s.yaml.

package update

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// RepoBlock moves REPO_SYNC_URL of kubernetes/settings/repo-vars.yaml to repo.url of autark8s.yaml, and writes repo-vars.yaml as
// v0.2.0 renders it. The IMAGE_AUTOMATION_ keys move to image-automation-vars.yaml beside it, with a REPO_URL the render would
// change as IMAGE_AUTOMATION_REPO_URL. A file whose URL or keys v0.2.0 has no place for is named and left as it is.
type RepoBlock struct{}

const (
	settingsFolder      = "kubernetes/settings/"
	repoVarsFile        = settingsFolder + "repo-vars.yaml"
	imageAutomationFile = settingsFolder + "image-automation-vars.yaml"
	imageAutomationURL  = "IMAGE_AUTOMATION_REPO_URL"
)

// syncURL is a URL v0.2.0 takes as repo.url: its host and its path are what the HTTPS URL is made of.
var syncURL = regexp.MustCompile(`^(?:ssh://(?:[A-Za-z0-9._-]+@)?|https://)([a-z0-9][a-z0-9.-]*|\[[0-9a-f:]+\])(?::[0-9]+)?((?:/[A-Za-z0-9._~+-]+)+)$`)

// Apply moves the keys and returns the files it wrote, or nothing when there is nothing to move.
func (RepoBlock) Apply(env Env) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(env.Root, repoVarsFile))
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var vars struct {
		Data map[string]string `yaml:"data"`
	}
	if err := yaml.Unmarshal(raw, &vars); err != nil {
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
	leave := func(why string) ([]string, error) {
		fmt.Fprintf(env.Out, "left %s as it is: %s; then run `autark8s repo set <url>`, which writes the file from repo.url in %s\n", repoVarsFile, why, projectFile)
		return nil, nil
	}
	parts := syncURL.FindStringSubmatch(url)
	if parts == nil {
		return leave("its REPO_SYNC_URL is not ssh://<user>@<host>[:<port>]/<path> or https://<host>[:<port>]/<path>")
	}
	derived := url
	if strings.HasPrefix(url, "ssh://") {
		derived = "https://" + parts[1] + strings.TrimSuffix(parts[2], ".git") + ".git"
	}
	automation := map[string]string{}
	var others []string
	for key, value := range vars.Data {
		switch {
		case strings.HasPrefix(key, "IMAGE_AUTOMATION_"):
			automation[key] = value
		case key != "REPO_URL" && key != "REPO_SYNC_URL":
			others = append(others, key)
		}
	}
	if len(others) > 0 {
		slices.Sort(others)
		return leave("move " + strings.Join(others, ", ") + " to another settings file")
	}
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
	if err := addRepo(env.Root, url); err != nil {
		return changed, err
	}
	changed = append(changed, projectFile)
	rendered := clusterSyncHeader + projectFile + ". Don't edit.\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: repo-vars\n  namespace: flux-system\n" +
		"data:\n  REPO_URL: " + derived + "\n  REPO_SYNC_URL: " + url + "\n"
	if err := os.WriteFile(filepath.Join(env.Root, repoVarsFile), []byte(rendered), 0o644); err != nil {
		return changed, err
	}
	return append(changed, repoVarsFile), nil
}

// writeAutomation writes the image automation's settings and lists the file in the settings' kustomization.
func writeAutomation(root string, vars map[string]string) ([]string, error) {
	var out bytes.Buffer
	out.WriteString("# The image automation's own settings (infra:image-automation); every cluster that runs it reads them.\n")
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(struct {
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
	}{"image-automation-vars", "flux-system"}, vars}); err != nil {
		return nil, err
	}
	changed, err := AddFile{Path: imageAutomationFile, Content: out.String()}.Apply(Env{Root: root})
	if err != nil {
		return nil, err
	}
	if len(changed) == 0 {
		return nil, fmt.Errorf("%s exists already: move the IMAGE_AUTOMATION_ keys of %s into it", imageAutomationFile, repoVarsFile)
	}
	list := settingsFolder + "kustomization.yaml"
	if _, err := kustomization.Add(filepath.Join(root, list), []kustomization.Entry{{List: "resources", Value: filepath.Base(imageAutomationFile)}}); err != nil {
		return changed, err
	}
	return append(changed, list), nil
}

// addRepo adds repo.url to the project file.
func addRepo(root, url string) error {
	return yamledit.Edit(filepath.Join(root, projectFile), func(docs []*yaml.Node) (bool, error) {
		if len(docs[0].Content) == 0 {
			docs[0].Content = []*yaml.Node{{Kind: yaml.MappingNode}}
		}
		repo, err := yamledit.EnsureMap(docs[0].Content[0], "repo")
		if err != nil {
			return false, fmt.Errorf("%s: %w", projectFile, err)
		}
		repo.Content = append(repo.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "url"}, &yaml.Node{Kind: yaml.ScalarNode, Value: url})
		return true, nil
	})
}
