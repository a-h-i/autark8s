// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// raise.go holds the step that raises the versions of the platform's core parts in a project's own files to the CLI's.

package update

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/textfile"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	yqRepository  = "mikefarah/yq"
	yqStarter     = "lgtm/alertmanager-patch.yaml"
	yqFile        = "kubernetes/" + clusterToken + "/apps/lgtm/alertmanager-patch.yaml"
	noExactReason = "is not one exact version"
	notPlain      = "it is not written as a plain value"
)

// finding is one pinned thing of a file that is behind, with what it is raised to and the edits that do it, or that update leaves, with why.
type finding struct {
	what, why string
	raised    string
	edits     []textEdit
}

// textEdit puts text in place of a range of a file's bytes.
type textEdit struct {
	start, end int
	text       string
}

// replacing returns the edit that gives a one-line YAML value another text, inside its quotes.
func replacing(doc []byte, value *yaml.Node, text string) (textEdit, error) {
	start, end, err := scalarSpan(doc, value)
	return textEdit{start, end, text}, err
}

// withEdits returns doc with the edits made; those at one place go in their order.
func withEdits(doc []byte, edits []textEdit) []byte {
	edits = slices.Clone(edits)
	slices.SortStableFunc(edits, func(a, b textEdit) int { return a.start - b.start })
	var out []byte
	at := 0
	for _, e := range edits {
		out = append(out, doc[at:e.start]...)
		out = append(out, e.text...)
		at = e.end
	}
	return append(out, doc[at:]...)
}

// starterPin is one kind of file the step raises: its path, and what to find in it.
type starterPin struct {
	path string
	find func(doc []byte) ([]finding, error)
}

// inYAML is a find over the documents of a YAML file.
func inYAML(find func(doc []byte, docs []*yaml.Node) []finding) func([]byte) ([]finding, error) {
	return func(doc []byte) ([]finding, error) {
		docs, err := yamlDocuments(doc)
		if err != nil {
			return nil, errors.New("it is not YAML update can read")
		}
		return find(doc, docs), nil
	}
}

// raiseVersions raises, and never lowers, the versions the platform's core files in a project pin: the Ansible
// collections, which it moves from Galaxy to GitHub, and Mimir's yq image. It also sets the OpenTofu providers (moveProviders). It says what it leaves.
type raiseVersions struct{ st *state }

// Apply edits only the values that are behind, in files git tracks or the update already changed, and records each file before writing it.
func (r raiseVersions) Apply(env Env) ([]string, error) {
	files, err := starterPins(env.Root)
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
	moved, err := r.moveProviders(env)
	return append(changed, moved...), err
}

// raise raises the values of the file at rel, and says whether it wrote it. It writes only what find can read again.
func (r raiseVersions) raise(env Env, rel string, find func([]byte) ([]finding, error)) (bool, error) {
	path := filepath.Join(env.Root, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	leave := func(what, why string) { sayLeft(env.Out, rel, what, why) }
	if !info.Mode().IsRegular() {
		leave("the versions", "it is not a regular file")
		return false, nil
	}
	doc, err := textfile.Read(path)
	if err != nil {
		return false, err
	}
	edited, behind := raiseText(env.Out, rel, doc, find)
	if edited == nil {
		return false, nil
	}
	ours, err := r.mayWrite(env.Root, rel)
	if err != nil {
		return false, err
	}
	if !ours {
		leave("the versions", "git does not track it; raise "+strings.Join(behind, ", ")+" yourself")
		return false, nil
	}
	if err := r.write(env.Root, rel, edited, info.Mode().Perm()); err != nil {
		return false, err
	}
	return true, nil
}

// mayWrite says whether git tracks the file at rel, or the update already changed it.
func (r raiseVersions) mayWrite(root, rel string) (bool, error) {
	tracked, err := gitFiles(root, "ls-files", "--cached", "--", rel)
	return slices.Contains(tracked, rel) || slices.Contains(r.st.Pending.Changed, rel), err
}

// write records the file at rel as the update's, then writes it.
func (r raiseVersions) write(root, rel string, text []byte, perm os.FileMode) error {
	owned := slices.Contains(r.st.Pending.Changed, rel)
	r.st.Pending.Changed = unionOf(r.st.Pending.Changed, []string{rel})
	if err := r.st.save(root); err != nil {
		return err
	}
	err := atomicfile.Write(filepath.Join(root, filepath.FromSlash(rel)), text, perm)
	// The file is as it was, so --abort must not take it for one this step changed.
	if err != nil && !owned {
		r.st.Pending.Changed = slices.DeleteFunc(r.st.Pending.Changed, func(f string) bool { return f == rel })
		err = errors.Join(err, r.st.save(root))
	}
	return err
}

// sayLeft says what of the file at rel stays as it is, and why.
func sayLeft(out io.Writer, rel, what, why string) {
	fmt.Fprintf(out, "left %s in %s as it is: %s\n", what, rel, why)
}

// raiseText returns doc, the text of the file at rel, with what is behind raised, and names what it raised; it says what it leaves, and returns nil when nothing is to be written.
func raiseText(out io.Writer, rel string, doc []byte, find func([]byte) ([]finding, error)) (edited []byte, behind []string) {
	found, err := find(doc)
	if err != nil {
		sayLeft(out, rel, "the versions", err.Error())
		return nil, nil
	}
	var edits []textEdit
	for _, f := range found {
		if f.why != "" {
			sayLeft(out, rel, f.what, f.why)
			continue
		}
		edits = append(edits, f.edits...)
		behind = append(behind, f.what+" to "+f.raised)
	}
	if len(edits) == 0 {
		return nil, nil
	}
	edited = withEdits(doc, edits)
	if _, err := find(edited); err != nil {
		sayLeft(out, rel, "the versions", "update can't change it and keep it readable; raise "+strings.Join(behind, ", ")+" yourself")
		return nil, nil
	}
	return edited, behind
}

// starterPins returns the files to raise, with the wanted versions out of the starters the CLI embeds. The install
// task comes after the collections, as it depends on what their file then holds.
func starterPins(root string) ([]starterPin, error) {
	collections, err := starterCollections()
	if err != nil {
		return nil, err
	}
	yq, err := starterYQ()
	if err != nil {
		return nil, err
	}
	return []starterPin{
		{ansibleFile, inYAML(func(doc []byte, docs []*yaml.Node) []finding { return findCollections(doc, docs, collections) })},
		installPin(root, collections),
		{yqFile, inYAML(func(doc []byte, docs []*yaml.Node) []finding { return findYQ(doc, docs, yq) })},
	}, nil
}

// resource is what tells one Kubernetes resource of a file from another.
type resource struct{ kind, name, namespace string }

func resourceOf(doc *yaml.Node) resource {
	metadata := yamledit.Get(doc, "metadata")
	return resource{yamledit.Scalar(doc, "kind"), yamledit.Scalar(metadata, "name"), yamledit.Scalar(metadata, "namespace")}
}

// yqPin is the starter's yq container, by its resource and name, and its image.
type yqPin struct {
	resource  resource
	container string
	image     imageRef
}

func starterYQ() (yqPin, error) {
	raw, err := component.StarterFile(yqStarter)
	if err != nil {
		return yqPin{}, err
	}
	docs, err := yamlDocuments(raw)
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

// compareExact orders two exact versions, and says whether both are.
func compareExact(current, wanted string) (order int, ok bool) {
	c, cerr := parseVersion("v" + current)
	w, werr := parseVersion("v" + wanted)
	if cerr != nil || werr != nil || !c.full() || !w.full() {
		return 0, false
	}
	return c.compare(w), true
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
func findYQ(doc []byte, docs []*yaml.Node, want yqPin) []finding {
	var out []finding
	var containers []*yaml.Node
	for _, d := range docs {
		if resourceOf(d) == want.resource {
			containers = append(containers, initContainers(d)...)
		}
	}
	for _, m := range containers {
		image := yamledit.Get(m, "image")
		if yamledit.Scalar(m, "name") != want.container || image == nil {
			continue
		}
		if image.Kind != yaml.ScalarNode {
			out = append(out, finding{what: "the image of " + want.container, why: notPlain})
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
		order, ok := compareExact(ref.tag, want.image.tag)
		if !ok {
			out = append(out, finding{what: yqRepository, why: fmt.Sprintf("%q %s", ref.tag, noExactReason)})
			continue
		}
		if order >= 0 {
			continue
		}
		edit, err := replacing(doc, image, raised)
		if err != nil {
			out = append(out, finding{what: yqRepository, why: notPlain})
			continue
		}
		out = append(out, finding{what: yqRepository, raised: raised, edits: []textEdit{edit}})
	}
	return out
}
