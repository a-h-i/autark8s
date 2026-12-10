// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// merge.go holds the step that merges a file of the project three ways with the file as the version ships it.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"sigs.k8s.io/kustomize/kyaml/kio"
	"sigs.k8s.io/kustomize/kyaml/openapi"
	"sigs.k8s.io/kustomize/kyaml/yaml"
	"sigs.k8s.io/kustomize/kyaml/yaml/merge3"
	"sigs.k8s.io/kustomize/kyaml/yaml/walk"
)

// Merge merges Path, relative to the project, with Theirs, the file as the version ships it. Bases holds the
// file as each release that shipped it differently shipped it, by release.
type Merge struct {
	Path   string
	Theirs string
	Bases  map[string]string
}

// Apply leaves a missing file alone, and writes the merge into one that differs from theirs. A merge with a
// conflict is written with git's markers, and stops the update.
func (m Merge) Apply(env Env) ([]string, error) {
	path := filepath.Join(env.Root, filepath.FromSlash(m.Path))
	ours, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	baseTag, base, err := m.base(env.From)
	if err != nil {
		return nil, err
	}
	merged, by, err := mergeFile(m.Path, string(ours), base, m.Theirs, baseTag, env.Version)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m.Path, err)
	}
	if by == mergedNothing {
		return nil, nil
	}
	if err := os.WriteFile(path, []byte(merged), 0o644); err != nil {
		return nil, err
	}
	if by == mergedConflict {
		return []string{m.Path}, &Stop{Files: []Unsettled{{File: m.Path, Why: "conflict"}}}
	}
	return []string{m.Path}, nil
}

// base returns the base of the newest release at or before from, and that release.
func (m Merge) base(from string) (string, string, error) {
	at, err := parseVersion(from)
	if err != nil {
		return "", "", fmt.Errorf("%s: the release the project comes from: %w", m.Path, err)
	}
	var best version
	found := false
	for tag := range m.Bases {
		v, err := parseVersion(tag)
		if err != nil {
			return "", "", fmt.Errorf("%s: a base's release: %w", m.Path, err)
		}
		if v.compare(at) <= 0 && (!found || v.compare(best) > 0) {
			best, found = v, true
		}
	}
	if !found {
		return "", "", fmt.Errorf("%s: no base for a project that comes from %s", m.Path, from)
	}
	return best.tag, m.Bases[best.tag], nil
}

// mergedBy is the rule that settled a merge.
type mergedBy int

const (
	mergedNothing mergedBy = iota
	mergedTheirs
	mergedByGit
	mergedByKyaml
	mergedConflict
)

// mergeFile merges ours with theirs from base, by the first rule that settles it: ours equal to theirs, ours equal
// to the base, git merge-file, then kyaml's structural merge. A merge of a YAML file that checkYAML refuses settles
// nothing. When no rule settles it, it returns git's merge with its conflict markers, labelled with the base's release
// and theirs, or the whole of each side between markers when git merged it.
func mergeFile(path, ours, base, theirs, baseTag, theirsTag string) (string, mergedBy, error) {
	if ours == theirs {
		return ours, mergedNothing, nil
	}
	if ours == base {
		return theirs, mergedTheirs, nil
	}
	merged, clean, err := gitMergeFile(ours, base, theirs, baseTag, theirsTag)
	if err != nil {
		return "", 0, err
	}
	if clean && accepted(path, merged) {
		return merged, mergedByGit, nil
	}
	if structural, ok := mergeYAML(ours, base, theirs); ok && accepted(path, structural) {
		return structural, mergedByKyaml, nil
	}
	if clean {
		merged = "<<<<<<< ours\n" + withNewline(ours) + "||||||| " + baseTag + "\n" + withNewline(base) + "=======\n" + withNewline(theirs) + ">>>>>>> " + theirsTag + "\n"
	}
	return merged, mergedConflict, nil
}

// accepted says whether a merge of path can be written: any merge of a file that is not YAML, and one checkYAML takes.
func accepted(path, merged string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext != ".yaml" && ext != ".yml" || checkYAML([]byte(merged)) == nil
}

func withNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// gitMergeFile runs git merge-file on copies of the three and returns its output, and whether it merged cleanly.
func gitMergeFile(ours, base, theirs, baseTag, theirsTag string) (string, bool, error) {
	dir, err := os.MkdirTemp("", "autark8s-merge-")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(dir)
	files := []string{filepath.Join(dir, "ours"), filepath.Join(dir, "base"), filepath.Join(dir, "theirs")}
	for i, content := range []string{ours, base, theirs} {
		if err := os.WriteFile(files[i], []byte(content), 0o600); err != nil {
			return "", false, err
		}
	}
	cmd := exec.Command("git", "merge-file", "-p", "--diff3", "-L", "ours", "-L", baseTag, "-L", theirsTag, files[0], files[1], files[2])
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out.String(), true, nil
	case errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128:
		return out.String(), false, nil
	default:
		return "", false, fmt.Errorf("git merge-file: %w: %s", err, bytes.TrimSpace(errOut.Bytes()))
	}
}

// mergeYAML merges three single YAML documents with kyaml's merge3, lists of maps keyed by their name. It fails on a
// field both sides changed to different values, on a field one side removed and the other changed, and on
// anything kyaml can't merge.
func mergeYAML(ours, base, theirs string) (string, bool) {
	var docs [3]*yaml.RNode
	for i, s := range []string{ours, base, theirs} {
		nodes, err := kio.FromBytes([]byte(s))
		if err != nil || len(nodes) != 1 {
			return "", false
		}
		docs[i] = nodes[0]
	}
	v := &strictVisitor{}
	merged, err := walk.Walker{
		Visitor:               v,
		VisitKeysAsScalars:    true,
		InferAssociativeLists: true,
		Sources:               docs[:],
	}.Walk()
	if err != nil || v.conflict {
		return "", false
	}
	out, err := yaml.MarshalWithOptions(merged.Document(), &yaml.EncoderOptions{SeqIndent: yaml.SequenceIndentStyle(yaml.DeriveSeqIndentStyle(ours))})
	return string(out), err == nil
}

// strictVisitor is kyaml's three-way merge, which takes theirs where both sides changed a field; it marks a conflict there instead.
type strictVisitor struct {
	merge3.Visitor
	conflict bool
}

func (v *strictVisitor) VisitScalar(nodes walk.Sources, s *openapi.ResourceSchema) (*yaml.RNode, error) {
	v.checkValue(nodes)
	return v.Visitor.VisitScalar(nodes, s)
}

func (v *strictVisitor) VisitList(nodes walk.Sources, s *openapi.ResourceSchema, kind walk.ListKind) (*yaml.RNode, error) {
	if kind == walk.AssociativeList {
		v.checkRemoved(nodes)
	} else {
		v.checkValue(nodes)
	}
	return v.Visitor.VisitList(nodes, s, kind)
}

// VisitMap starts a map only theirs has from theirs, so its fields keep their order.
func (v *strictVisitor) VisitMap(nodes walk.Sources, s *openapi.ResourceSchema) (*yaml.RNode, error) {
	v.checkRemoved(nodes)
	if nodes.Dest() == nil && !yaml.IsMissingOrNull(nodes.Updated()) {
		return nodes.Updated().Copy(), nil
	}
	return v.Visitor.VisitMap(nodes, s)
}

// checkValue marks a value both sides changed, to different values.
func (v *strictVisitor) checkValue(nodes walk.Sources) {
	o, d, u := canonical(nodes.Origin()), canonical(nodes.Dest()), canonical(nodes.Updated())
	if d != o && u != o && d != u {
		v.conflict = true
	}
}

// checkRemoved marks a map or keyed list one side removed and the other changed; their fields merge one by one.
func (v *strictVisitor) checkRemoved(nodes walk.Sources) {
	o, d, u := canonical(nodes.Origin()), canonical(nodes.Dest()), canonical(nodes.Updated())
	if o == "" {
		return
	}
	if (d == "" && u != o) || (u == "" && d != o) {
		v.conflict = true
	}
}

// canonical is the node's value without comments or style, or "" when it is missing or null.
func canonical(n *yaml.RNode) string {
	if yaml.IsMissingOrNull(n) {
		return ""
	}
	c := n.Copy()
	plain(c.YNode())
	s, err := c.String()
	if err != nil {
		return "\x00" + n.MustString()
	}
	return s
}

func plain(n *yaml.Node) {
	n.HeadComment, n.LineComment, n.FootComment, n.Style = "", "", "", 0
	for _, c := range n.Content {
		plain(c)
	}
}
