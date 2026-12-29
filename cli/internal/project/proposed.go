// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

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

// proposedTree is a copy of the project at root with files written into it, for planning what follows from them
// before the project has them. It leaves .git and .terraform out; the caller removes it.
func proposedTree(root string, files []file) (tree string, err error) {
	var proposed []string
	for _, f := range files {
		rel, err := filepath.Rel(root, f.path)
		if err != nil {
			return "", err
		}
		proposed = append(proposed, rel)
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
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
	if tree, err = filepath.EvalSymlinks(made); err != nil {
		return "", err
	}
	if err = (treeCopy{root, tree, proposed}).copy(root, tree); err != nil {
		return "", err
	}
	for i, f := range files {
		path := filepath.Join(tree, proposed[i])
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		// A link is replaced, so the write never reaches what it leads to.
		if err = os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err = os.WriteFile(path, f.content, 0o644); err != nil {
			return "", err
		}
	}
	return tree, nil
}

// treeCopy copies a project at root into tree; proposed are the files to be written there, from the root.
type treeCopy struct {
	root, tree string
	proposed   []string
}

func (c treeCopy) copy(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(to, rel)
		switch {
		case d.IsDir() && (d.Name() == ".git" || d.Name() == ".terraform"):
			return filepath.SkipDir
		case d.IsDir():
			return os.MkdirAll(dest, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			return c.link(path, dest)
		case d.Type().IsRegular():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(dest, content, 0o600)
		}
		return nil
	})
}

// link makes dest what the link at path is: a link into the copy for one into the project, else to the same place.
// A linked folder that a proposed file goes into is copied, so the write stays in the copy.
func (c treeCopy) link(path, dest string) error {
	target, err := os.Readlink(path)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	below, err := filepath.Rel(c.tree, dest)
	if err != nil {
		return err
	}
	written := slices.ContainsFunc(c.proposed, func(p string) bool { return strings.HasPrefix(p, below+string(filepath.Separator)) })
	if info, err := os.Stat(target); written && err == nil && info.IsDir() {
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil {
			return err
		}
		return c.copy(resolved, dest)
	}
	if rel, err := filepath.Rel(c.root, target); err == nil && filepath.IsLocal(rel) {
		target = filepath.Join(c.tree, rel)
	}
	return os.Symlink(target, dest)
}

// renamed is an error that names one folder where the text of its cause names another.
type renamed struct {
	cause    error
	from, to string
}

func (r renamed) Error() string { return strings.ReplaceAll(r.cause.Error(), r.from, r.to) }

func (r renamed) Unwrap() error { return r.cause }

// planEntailed plans what follows from files before the project has them: entail reads a copy that does, and its
// tools run in the project.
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
