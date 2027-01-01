// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// merge.go holds the step that merges a file of the project three ways with the file as the version ships it.

package update

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/textfile"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// clusterToken stands for a cluster's name in a Merge's Path.
const clusterToken = "<cluster>"

// Merge merges Path, relative to the project, with Theirs, the file as the version ships it. Bases holds the
// file as each release that shipped it differently shipped it, by release. A Path with clusterToken is merged
// once for each cluster with a Flux entry file under kubernetes/ that has the file.
type Merge struct {
	Path   string
	Theirs string
	Bases  map[string]string
}

// Apply leaves a missing file alone, and writes the merge into one that differs from theirs. A merge with a
// conflict is written with git's markers, and stops the update once every file is merged.
func (m Merge) Apply(env Env) ([]string, error) {
	paths, err := clusterPaths(env.Root, m.Path)
	if err != nil {
		return nil, err
	}
	var changed []string
	var stop Stop
	for _, p := range paths {
		conflict, wrote, err := m.applyTo(env, p)
		if wrote {
			changed = append(changed, p)
		}
		if err != nil {
			return changed, err
		}
		if conflict {
			stop.Files = append(stop.Files, Unsettled{File: p, Kind: Conflict})
		}
	}
	if len(stop.Files) > 0 {
		return changed, &stop
	}
	return changed, nil
}

// clusterPaths returns path, or path for each cluster with a Flux entry file in the project.
func clusterPaths(root, path string) ([]string, error) {
	if !strings.Contains(path, clusterToken) {
		return []string{path}, nil
	}
	entries, err := topology.EntryFiles(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		out = append(out, strings.ReplaceAll(path, clusterToken, e.Cluster))
	}
	return out, nil
}

// applyTo merges the file at rel, and says whether it holds conflict markers and whether it was written.
func (m Merge) applyTo(env Env, rel string) (conflict, wrote bool, err error) {
	path := filepath.Join(env.Root, filepath.FromSlash(rel))
	ours, err := textfile.Read(path)
	if os.IsNotExist(err) {
		return false, false, nil
	} else if err != nil {
		return false, false, err
	}
	baseTag, base, err := m.base(env.From, env.Version)
	if err != nil {
		return false, false, err
	}
	merged, by, err := mergeFile(rel, string(ours), base, m.Theirs, baseTag, env.Version)
	if err != nil {
		return false, false, fmt.Errorf("%s: %w", rel, err)
	}
	if by == mergedNothing {
		return false, false, nil
	}
	return by == mergedConflict, true, os.WriteFile(path, []byte(merged), 0o644)
}

// base returns the file as the project got it at from, and the release that shipped it: the base of the newest
// release at or before from. From a release candidate of to, whose snapshot merged the file already, it is theirs,
// unless Bases holds the file as an earlier candidate of to shipped it.
func (m Merge) base(from, to string) (string, string, error) {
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
	if target, err := parseVersion(to); err == nil && !at.full() && at.release() == target.release() && (!found || best.release() != at.release()) {
		return from, m.Theirs, nil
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
	mergedConflict
)

// mergeFile merges ours with theirs from base, by the first rule that settles it: ours equal to theirs, ours equal
// to the base, then git merge-file, whose merge of a YAML file must pass checkYAML. When none does, it returns git's
// merge with its conflict markers, labelled with the base's release and theirs, or the whole of each side between
// markers when git merged it. The merge is by lines, each with its owner (markOwners): a
// structural YAML merge brings back an entry ours deleted, drops an explicit null, and loses a change to a list whose
// entries share a name.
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
	if !clean {
		return merged, mergedConflict, nil
	}
	if accepted(path, merged) {
		if merged == ours {
			return ours, mergedNothing, nil
		}
		return merged, mergedByGit, nil
	}
	whole := "<<<<<<< ours\n" + withNewline(ours) + "||||||| " + baseTag + "\n" + withNewline(base) + "=======\n" + withNewline(theirs) + ">>>>>>> " + theirsTag + "\n"
	return whole, mergedConflict, nil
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

var (
	ownerMark       = regexp.MustCompile(`(?m)^\x01[0-9a-f]{16}`)
	trailingComment = regexp.MustCompile(`\s#.*$`)
)

// markOwners puts a mark of fixed length before each line of text, so that git matches only lines of the same owner: the
// list item around the line, and each other line it is indented below that shared has.
func markOwners(text string, shared map[string]bool) string {
	type parent struct {
		indent int
		line   string
	}
	var parents []parent
	var out strings.Builder
	for line := range strings.Lines(text) {
		content := strings.TrimSpace(line)
		depth := len(line) - len(strings.TrimLeft(line, " \t"))
		for content != "" && len(parents) > 0 && parents[len(parents)-1].indent >= depth {
			parents = parents[:len(parents)-1]
		}
		owner, inItem := "", false
		for i := len(parents) - 1; i >= 0; i-- {
			p := parents[i].line
			nearestItem := !inItem && strings.HasPrefix(p, "- ")
			inItem = inItem || nearestItem
			if nearestItem || shared[p] {
				owner += p + "\n"
			}
		}
		fmt.Fprintf(&out, "\x01%.8x%s", sha256.Sum256([]byte(owner)), line)
		if content != "" && !strings.HasPrefix(content, "#") {
			parents = append(parents, parent{depth, withoutComment(content)})
		}
	}
	return out.String()
}

func withoutComment(line string) string {
	return strings.TrimSpace(trailingComment.ReplaceAllString(line, ""))
}

// sharedLines are the lines that every text has, without their indentation and trailing comment.
func sharedLines(texts ...string) map[string]bool {
	in := map[string]int{}
	for i, text := range texts {
		for line := range strings.Lines(text) {
			if line = withoutComment(strings.TrimSpace(line)); in[line] == i {
				in[line]++
			}
		}
	}
	shared := map[string]bool{}
	for line, n := range in {
		shared[line] = n == len(texts)
	}
	return shared
}

// gitMergeFile runs git merge-file on copies of the three, their lines marked with their owners, and returns its output
// without the marks, and whether it merged cleanly.
func gitMergeFile(ours, base, theirs, baseTag, theirsTag string) (string, bool, error) {
	dir, err := os.MkdirTemp("", "autark8s-merge-")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(dir)
	files := []string{filepath.Join(dir, "ours"), filepath.Join(dir, "base"), filepath.Join(dir, "theirs")}
	shared := sharedLines(ours, base, theirs)
	for i, content := range []string{ours, base, theirs} {
		if err := os.WriteFile(files[i], []byte(markOwners(content, shared)), 0o600); err != nil {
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
		return ownerMark.ReplaceAllString(out.String(), ""), true, nil
	case errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128:
		return ownerMark.ReplaceAllString(out.String(), ""), false, nil
	default:
		return "", false, fmt.Errorf("git merge-file: %w: %s", err, bytes.TrimSpace(errOut.Bytes()))
	}
}
