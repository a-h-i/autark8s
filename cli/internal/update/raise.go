// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// raise.go holds the step that raises the versions a starter pins in a project's own files to the CLI's.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	yqRepository   = "mikefarah/yq"
	yqStarter      = "lgtm/alertmanager-patch.yaml"
	yqFile         = "kubernetes/" + clusterToken + "/apps/lgtm/alertmanager-patch.yaml"
	forgejoStarter = "forgejo/image-patch.yaml"
	forgejoFile    = "kubernetes/" + clusterToken + "/apps/forgejo/image-patch.yaml"
	noExactReason  = "is not one exact version"
)

// finding is one pinned value of a file that is behind, with its new text, or that update cannot raise, with why.
type finding struct {
	what, why string
	node      *yaml.Node
	raised    string
}

// starterPin is one kind of file with versions a starter pins: its path, and what to find in it.
type starterPin struct {
	path string
	find func(docs []*yaml.Node) []finding
}

// raiseVersions raises, and never lowers, the versions the starters pin: the Ansible collections, the yq image and
// Forgejo. It adds nothing, and says what it leaves that is not the starter's to compare.
type raiseVersions struct{ st *state }

// Apply edits only the values that are behind, in the files git tracks, and records each file before writing it.
func (r raiseVersions) Apply(env Env) ([]string, error) {
	files, err := starterPins()
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, f := range files {
		paths, err := clusterPaths(env.Root, f.path)
		if err != nil {
			return changed, err
		}
		for _, rel := range paths {
			wrote, err := r.raise(env, rel, f.find)
			if wrote {
				changed = append(changed, rel)
			}
			if err != nil {
				return changed, err
			}
		}
	}
	return changed, nil
}

// raise raises the values of the file at rel, and says whether it wrote it.
func (r raiseVersions) raise(env Env, rel string, find func([]*yaml.Node) []finding) (bool, error) {
	path := filepath.Join(env.Root, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	leave := func(what, why string) { fmt.Fprintf(env.Out, "left %s in %s as it is: %s\n", what, rel, why) }
	if !info.Mode().IsRegular() {
		leave("the versions", "it is not a regular file")
		return false, nil
	}
	doc, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	docs, err := yamlDocuments(doc)
	if err != nil {
		leave("the versions", "it is not YAML update can read")
		return false, nil
	}
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	var behind []string
	for _, found := range find(docs) {
		if found.why != "" {
			leave(found.what, found.why)
			continue
		}
		start, end, err := scalarSpan(doc, found.node)
		if err != nil {
			leave(found.what, "it is not written as a plain value")
			continue
		}
		edits = append(edits, edit{start, end, found.raised})
		behind = append(behind, found.what+" to "+found.raised)
	}
	if len(edits) == 0 {
		return false, nil
	}
	tracked, err := gitFiles(env.Root, "ls-files", "--cached", "--", rel)
	if err != nil {
		return false, err
	}
	if !slices.Contains(tracked, rel) && !slices.Contains(r.st.Pending.Changed, rel) {
		leave("the versions", "git does not track it; raise "+strings.Join(behind, ", ")+" yourself")
		return false, nil
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.start - a.start })
	out := bytes.Clone(doc)
	for _, e := range edits {
		out = slices.Concat(out[:e.start], []byte(e.text), out[e.end:])
	}
	owned := slices.Contains(r.st.Pending.Changed, rel)
	r.st.Pending.Changed = unionOf(r.st.Pending.Changed, []string{rel})
	if err := r.st.save(env.Root); err != nil {
		return false, err
	}
	if err := writeAtomic(path, out, info.Mode().Perm()); err != nil {
		// The file is as it was, so --abort must not take it for one this step changed.
		if !owned {
			r.st.Pending.Changed = slices.DeleteFunc(r.st.Pending.Changed, func(f string) bool { return f == rel })
			err = errors.Join(err, r.st.save(env.Root))
		}
		return false, err
	}
	return true, nil
}

// starterPins reads the wanted versions out of the starters the CLI embeds.
func starterPins() ([]starterPin, error) {
	requirements, err := project.Requirements()
	if err != nil {
		return nil, err
	}
	docs, err := yamlDocuments(requirements)
	if err != nil {
		return nil, fmt.Errorf("the starter's %s: %w", ansibleFile, err)
	}
	collections := map[string]string{}
	for _, item := range collectionItems(docs) {
		if version := yamledit.Scalar(item, "version"); version != "" {
			collections[yamledit.Scalar(item, "name")] = version
		}
	}
	yq, err := starterYQ()
	if err != nil {
		return nil, err
	}
	forgejo, err := starterForgejo()
	if err != nil {
		return nil, err
	}
	return []starterPin{
		{ansibleFile, func(docs []*yaml.Node) []finding { return findCollections(docs, collections) }},
		{yqFile, func(docs []*yaml.Node) []finding { return findYQ(docs, yq) }},
		{forgejoFile, func(docs []*yaml.Node) []finding { return findForgejo(docs, forgejo) }},
	}, nil
}

func starterDocs(name string) ([]*yaml.Node, error) {
	raw, err := component.StarterFile(name)
	if err != nil {
		return nil, err
	}
	return yamlDocuments(raw)
}

// resource is what tells one Kubernetes resource of a file from another.
type resource struct{ kind, name, namespace string }

func resourceOf(doc *yaml.Node) resource {
	metadata := yamledit.Get(doc, "metadata")
	return resource{yamledit.Scalar(doc, "kind"), yamledit.Scalar(metadata, "name"), yamledit.Scalar(metadata, "namespace")}
}

// documentsOf returns the documents that are the resource.
func documentsOf(docs []*yaml.Node, want resource) []*yaml.Node {
	return slices.DeleteFunc(slices.Clone(docs), func(d *yaml.Node) bool { return resourceOf(d) != want })
}

// yqPin is the starter's yq container, by its resource and name, and its image.
type yqPin struct {
	resource  resource
	container string
	image     imageRef
}

func starterYQ() (yqPin, error) {
	docs, err := starterDocs(yqStarter)
	if err != nil {
		return yqPin{}, err
	}
	for _, d := range docs {
		for _, m := range initContainers(d) {
			ref := parseImage(yamledit.Scalar(m, "image"))
			if ref.isYQ() && ref.tag != "" && ref.digest != "" {
				return yqPin{resourceOf(d), yamledit.Scalar(m, "name"), ref}, nil
			}
		}
	}
	return yqPin{}, fmt.Errorf("the starter's %s pins no %s image by tag and digest", yqStarter, yqRepository)
}

// forgejoPin is the starter's Forgejo release, by its resource, and its tag.
type forgejoPin struct {
	resource resource
	tag      string
}

func starterForgejo() (forgejoPin, error) {
	docs, err := starterDocs(forgejoStarter)
	if err != nil {
		return forgejoPin{}, err
	}
	for _, d := range docs {
		if tag := yamledit.Scalar(forgejoImage(d), "tag"); tag != "" {
			return forgejoPin{resourceOf(d), tag}, nil
		}
	}
	return forgejoPin{}, fmt.Errorf("the starter's %s pins no tag", forgejoStarter)
}

// collectionItems returns the entries under collections of a requirements file.
func collectionItems(docs []*yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, d := range docs {
		if list := yamledit.Get(d, "collections"); list != nil {
			out = append(out, list.Content...)
		}
	}
	return out
}

func findCollections(docs []*yaml.Node, want map[string]string) []finding {
	var out []finding
	for _, item := range collectionItems(docs) {
		name := yamledit.Scalar(item, "name")
		if item.Kind == yaml.ScalarNode {
			name, _, _ = strings.Cut(item.Value, ":")
		}
		wanted, ok := want[name]
		if !ok {
			continue
		}
		version := yamledit.Get(item, "version")
		kind := yamledit.Get(item, "type")
		switch {
		case yamledit.Get(item, "source") != nil || kind != nil && kind.Value != "galaxy":
			out = append(out, finding{what: name, why: "it comes from another source"})
		case version == nil:
			out = append(out, finding{what: name, why: "it has no version of its own to compare"})
		default:
			out = appendBehind(out, name, version, version.Value, wanted, wanted)
		}
	}
	return out
}

// appendBehind adds a finding when the current version is older than wanted, or cannot be compared with it.
func appendBehind(out []finding, what string, node *yaml.Node, current, wanted, raised string) []finding {
	older, ok := olderThan(current, wanted)
	switch {
	case !ok:
		return append(out, finding{what: what, why: fmt.Sprintf("%q %s", current, noExactReason)})
	case older:
		return append(out, finding{what: what, node: node, raised: raised})
	}
	return out
}

// olderThan says whether current is an older exact version than wanted, and whether both are exact versions.
func olderThan(current, wanted string) (older, ok bool) {
	c, cerr := parseVersion("v" + current)
	w, werr := parseVersion("v" + wanted)
	if cerr != nil || werr != nil || !c.full() || !w.full() {
		return false, false
	}
	return c.compare(w) < 0, true
}

// imageRef is a container image's reference, in its parts.
type imageRef struct{ repository, tag, digest string }

func parseImage(ref string) imageRef {
	var out imageRef
	out.repository, out.digest, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(out.repository, ":"); i > strings.LastIndex(out.repository, "/") {
		out.repository, out.tag = out.repository[:i], out.repository[i+1:]
	}
	return out
}

// isYQ says whether the image is yq on Docker Hub, with or without the registry's name.
func (r imageRef) isYQ() bool { return strings.TrimPrefix(r.repository, "docker.io/") == yqRepository }

// initContainers returns the init containers of the Alertmanager's values, where the starter has its yq one.
func initContainers(doc *yaml.Node) []*yaml.Node {
	alertmanager := yamledit.Get(yamledit.Get(yamledit.Get(doc, "spec"), "values"), "alertmanager")
	if list := yamledit.Get(alertmanager, "initContainers"); list != nil {
		return list.Content
	}
	return nil
}

// findYQ moves the tag and the digest of the starter's container together; a reference without a digest keeps none.
func findYQ(docs []*yaml.Node, want yqPin) []finding {
	var out []finding
	var containers []*yaml.Node
	for _, d := range documentsOf(docs, want.resource) {
		containers = append(containers, initContainers(d)...)
	}
	for _, m := range containers {
		image := yamledit.Get(m, "image")
		if yamledit.Scalar(m, "name") != want.container || image == nil || image.Kind != yaml.ScalarNode {
			continue
		}
		ref := parseImage(image.Value)
		if !ref.isYQ() {
			out = append(out, finding{what: "the image of " + want.container, why: fmt.Sprintf("%q is not %s", image.Value, yqRepository)})
			continue
		}
		raised := ref.repository + ":" + want.image.tag
		if ref.digest != "" {
			raised += "@" + want.image.digest
		}
		out = appendBehind(out, yqRepository, image, ref.tag, want.image.tag, raised)
	}
	return out
}

func forgejoImage(doc *yaml.Node) *yaml.Node {
	return yamledit.Get(yamledit.Get(yamledit.Get(doc, "spec"), "values"), "image")
}

// findForgejo raises within a major only: a newer major needs a step of its own that also moves the project's ImagePolicy range.
func findForgejo(docs []*yaml.Node, want forgejoPin) []finding {
	const what = "Forgejo's version"
	wanted := want.tag
	var out []finding
	for _, d := range documentsOf(docs, want.resource) {
		image := forgejoImage(d)
		tag := yamledit.Get(image, "tag")
		if tag == nil {
			continue
		}
		if slices.ContainsFunc([]string{"registry", "repository", "digest"}, func(k string) bool { return yamledit.Get(image, k) != nil }) {
			out = append(out, finding{what: what, why: "it names its own image"})
			continue
		}
		older, ok := olderThan(tag.Value, wanted)
		if ok && older && major(tag.Value) != major(wanted) {
			out = append(out, finding{what: what, why: fmt.Sprintf("%s is a newer major than %s; upgrade it and its image policy yourself", wanted, tag.Value)})
			continue
		}
		out = appendBehind(out, what, tag, tag.Value, wanted, wanted)
	}
	return out
}

func major(version string) string {
	out, _, _ := strings.Cut(version, ".")
	return out
}
