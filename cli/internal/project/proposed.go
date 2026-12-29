// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// checkSchema refuses a file a command is about to write at rel, a path from the project's root, that fails its schema.
func checkSchema(rel string, content []byte) error {
	if _, err := topology.Validate(rel, content); err != nil {
		return fmt.Errorf("%w\nnothing was written", err)
	}
	return nil
}

// proposedSettings is the project file's text raw with the new cluster's age key, and state as the default backend
// unless it is nil. Only what it adds is judged by the schema.
func proposedSettings(raw []byte, name, recipient string, state *S3State) ([]byte, error) {
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if len(docs) == 0 {
		docs = []*yaml.Node{{Kind: yaml.DocumentNode}}
	}
	err = changeSettings(docs[0], func(file *yaml.Node) error {
		if err := setIn(file, []string{"clusters", name, "age_key"}, recipient); err != nil {
			return err
		}
		if state != nil {
			return setStateDefault(file, *state)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	text, err := yamledit.Encode(docs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	var written struct {
		Clusters map[string]any `yaml:"clusters"`
		State    map[string]any `yaml:"state"`
	}
	if err := yaml.Unmarshal(text, &written); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	added := map[string]any{"clusters": map[string]any{name: written.Clusters[name]}}
	if state != nil {
		added["state"] = written.State
	}
	judged, err := yaml.Marshal(added)
	if err != nil {
		return nil, err
	}
	return text, checkSchema(File, judged)
}

// proposedTree is a folder that holds files and links to what else a plan reads of the project at root, so that no
// other file of the project is opened. The caller removes it.
func proposedTree(root string, files []file) (tree string, err error) {
	written := map[string][]byte{}
	for _, f := range files {
		rel, err := filepath.Rel(root, f.path)
		if err != nil {
			return "", err
		}
		written[rel] = f.content
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return "", err
	}
	settings, proposed := written[File]
	if !proposed {
		if settings, err = os.ReadFile(filepath.Join(root, File)); err != nil {
			return "", err
		}
	}
	outside, err := addCertificates(root, settings, written)
	if err != nil {
		return "", err
	}
	made, err := os.MkdirTemp("", "autark8s-proposed-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(made))
		}
	}()
	// Errors name the folder as its links resolve, so that the project's root replaces it in them.
	if tree, err = filepath.EvalSymlinks(made); err != nil {
		return "", err
	}
	s := staging{root, tree, slices.Collect(maps.Keys(written))}
	inputs := append(takenIn(root), File, HostsSecrets, "topology", "kubernetes")
	inputs = append(inputs, outside...)
	// Sorted, so that a folder is linked before anything inside it.
	slices.Sort(inputs)
	for _, rel := range inputs {
		if err = s.expose(rel); err != nil {
			return "", err
		}
	}
	for rel, content := range written {
		path := filepath.Join(tree, rel)
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err = os.WriteFile(path, content, 0o644); err != nil {
			return "", err
		}
	}
	return tree, nil
}

// staging links a project at root into tree; written are the files the tree holds itself, from the root.
type staging struct {
	root, tree string
	written    []string
}

// expose links the project's rel into the tree. A folder that a written file goes into is made instead, and what it
// holds exposed, so nothing is written through a link.
func (s staging) expose(rel string) error {
	from, to := filepath.Join(s.root, rel), filepath.Join(s.tree, rel)
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if slices.ContainsFunc(s.written, func(w string) bool { return strings.HasPrefix(w, rel+string(filepath.Separator)) }) {
		if err := os.MkdirAll(to, 0o755); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := s.expose(filepath.Join(rel, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := os.Lstat(to); err == nil || slices.Contains(s.written, rel) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.Symlink(from, to)
}

// addCertificates adds to written the certificate files settings name: one is refused unless it resolves inside the
// folder it is read from, so a link to the project's would not do. outside are those that are to be refused.
func addCertificates(root string, settings []byte, written map[string][]byte) (outside []string, err error) {
	var doc struct {
		Trust struct {
			Roots []string `yaml:"roots"`
		} `yaml:"trust"`
		Certificates struct {
			Issuers map[string]struct {
				ACME struct {
					CARoots []string `yaml:"ca_roots"`
				} `yaml:"acme"`
			} `yaml:"issuers"`
		} `yaml:"certificates"`
	}
	// What does not decode is refused by the plan, which reads it again.
	_ = yaml.Unmarshal(settings, &doc)
	paths := doc.Trust.Roots
	for _, issuer := range doc.Certificates.Issuers {
		paths = append(paths, issuer.ACME.CARoots...)
	}
	for _, p := range paths {
		rel := filepath.Clean(p)
		if !filepath.IsLocal(rel) {
			continue
		}
		target, err := filepath.EvalSymlinks(filepath.Join(root, rel))
		if err != nil {
			continue
		}
		if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if inside, err := filepath.Rel(root, target); err != nil || !filepath.IsLocal(inside) {
			outside = append(outside, rel)
			continue
		}
		if written[rel], err = os.ReadFile(target); err != nil {
			return nil, err
		}
	}
	return outside, nil
}

// takenIn are the files and folders outside kubernetes/ that the clusters' kustomizations take in, from root. What
// can't be read is left to the plan.
func takenIn(root string) []string {
	var out []string
	seen := map[string]bool{}
	var follow func(folder string)
	follow = func(folder string) {
		if seen[folder] {
			return
		}
		seen[folder] = true
		for _, list := range []string{"resources", "components"} {
			entries, err := kustomization.Values(kustomization.File(filepath.Join(root, folder)), list)
			if err != nil {
				continue
			}
			for _, e := range entries {
				rel := filepath.Join(folder, filepath.FromSlash(e))
				if !filepath.IsLocal(rel) || rel == "." || strings.Contains("/"+e, "/autark8s/") {
					continue
				}
				if !strings.HasPrefix(rel, "kubernetes"+string(filepath.Separator)) {
					out = append(out, rel)
				}
				if info, err := os.Stat(filepath.Join(root, rel)); err == nil && info.IsDir() {
					follow(rel)
				}
			}
		}
	}
	for _, layer := range []string{"controllers", "configs", "apps"} {
		// The pattern is fixed, so Glob cannot fail.
		folders, _ := fs.Glob(os.DirFS(root), "kubernetes/*/"+layer)
		for _, f := range folders {
			follow(filepath.FromSlash(f))
		}
	}
	return out
}

// renamed is an error that names one folder where the text of its cause names another.
type renamed struct {
	cause    error
	from, to string
}

func (r renamed) Error() string { return strings.ReplaceAll(r.cause.Error(), r.from, r.to) }

func (r renamed) Unwrap() error { return r.cause }

// planEntailed plans what follows from files before the project has them: entail reads a folder that has them, and
// its tools run in the project.
func planEntailed(env tool.Env, files []file, entail func(tool.Env) (Entailed, error)) (Entailed, error) {
	tree, err := proposedTree(env.Root(), files)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tree)
	entailed, err := entail(env.Over(tree).In(env.Root()))
	if err != nil {
		return nil, renamed{err, tree, env.Root()}
	}
	return entailed, nil
}
