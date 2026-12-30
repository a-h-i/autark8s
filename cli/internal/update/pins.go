// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// pins.go holds the pins: the places a project names the release, found in each file by its keys
// and moved by replacing only the value's bytes. The scan of each file is in pins_mise.go, pins_yaml.go
// and pins_hcl.go.

package update

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/textfile"
)

// pin is one place a file names the platform's release. The release the pin names is in release, or the
// pin is on a folder; a pin with neither (an artifact's digest) follows the pin beside it, or the project's release.
type pin struct {
	file, name string
	release    string
	folder     bool
	// artifact is the address the pin takes an artifact from, read over plain HTTP when insecure; upstream is the
	// artifact on ghcr.io it stands for, release.PlatformArtifact or ModuleArtifact; digest marks a digest pin.
	artifact, upstream string
	insecure, digest   bool
	// start and end are the byte range in the file that render's result replaces.
	start, end int
	render     func(tag string, digests release.Digests) (string, error)
	// toDigest, on a module source on ghcr.io by tag, returns the source by the release's verified digest instead.
	toDigest func(tag string, digests release.Digests) (string, error)
}

func (p pin) String() string { return p.file + ": " + p.name }

// pinSet is every pin of a project, and the files they are in.
type pinSet struct {
	root  string
	files map[string][]byte
	pins  []pin
	// missing are the platform tools mise.toml has no version of, which only a project on a folder may lack.
	missing []string
}

// readPins finds every pin of the project at root, each through the keys of the file that holds it.
func readPins(root string) (*pinSet, error) {
	s := &pinSet{root: root, files: map[string][]byte{}}
	for _, scan := range []func(*pinSet) error{(*pinSet).scanMise, (*pinSet).scanAnsible, (*pinSet).scanTofu, (*pinSet).scanKubernetes} {
		if err := scan(s); err != nil {
			return nil, err
		}
	}
	if len(s.missing) > 0 && len(s.folders()) == 0 {
		return nil, fmt.Errorf("%s pins no version of %s", miseFile, strings.Join(s.missing, " and "))
	}
	return s, nil
}

// read returns a file of the project, once.
func (s *pinSet) read(rel string) ([]byte, error) {
	if b, ok := s.files[rel]; ok {
		return b, nil
	}
	b, err := textfile.Read(filepath.Join(s.root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	s.files[rel] = b
	return b, nil
}

// add records a pin.
func (s *pinSet) add(p pin) { s.pins = append(s.pins, p) }

// folders returns the pins on a folder.
func (s *pinSet) folders() []pin {
	var out []pin
	for _, p := range s.pins {
		if p.folder {
			out = append(out, p)
		}
	}
	return out
}

// mirrors returns the pins whose artifact is not the one on ghcr.io they stand for.
func (s *pinSet) mirrors() []pin {
	var out []pin
	for _, p := range s.pins {
		if p.artifact != "" && p.artifact != p.upstream {
			out = append(out, p)
		}
	}
	return out
}

// release returns the one release every pin names, or an error that lists each pin with its release.
func (s *pinSet) release() (string, error) {
	seen := map[string]bool{}
	var lines []string
	for _, p := range s.pins {
		if p.release == "" {
			continue
		}
		seen[p.release] = true
		lines = append(lines, fmt.Sprintf("  %s: %s", p, p.release))
	}
	if len(seen) == 0 {
		return "", fmt.Errorf("the project pins no release of autark8s")
	}
	if len(seen) > 1 {
		return "", fmt.Errorf("the pins name different releases; make them name one, then run update again:\n%s", strings.Join(lines, "\n"))
	}
	for r := range seen {
		return r, nil
	}
	return "", nil
}

// refuseFolders says why a project with a pin on a folder cannot be updated, naming each.
func (s *pinSet) refuseFolders() error {
	folders := s.folders()
	if len(folders) == 0 {
		return nil
	}
	lines := make([]string, len(folders))
	for i, p := range folders {
		lines[i] = "  " + p.String()
	}
	return fmt.Errorf("the project pins a folder of the platform, not a release; it follows that checkout and cannot be updated:\n%s", strings.Join(lines, "\n"))
}

// apply moves every pin to the release tag and writes the files; it returns them, relative to the project. It refuses
// a project with a pin on a folder, which has no release to move to.
func (s *pinSet) apply(tag string, digests release.Digests) ([]string, error) {
	if err := s.refuseFolders(); err != nil {
		return nil, err
	}
	byFile := map[string][]pin{}
	for _, p := range s.pins {
		byFile[p.file] = append(byFile[p.file], p)
	}
	var changed []string
	for _, file := range slices.Sorted(maps.Keys(byFile)) {
		pins := byFile[file]
		sort.Slice(pins, func(i, j int) bool { return pins[i].start > pins[j].start })
		doc := s.files[file]
		out := append([]byte(nil), doc...)
		for _, p := range pins {
			text, err := p.render(tag, digests)
			if err != nil {
				return changed, fmt.Errorf("%s: %w", p, err)
			}
			out = append(out[:p.start:p.start], append([]byte(text), out[p.end:]...)...)
		}
		if string(out) == string(doc) {
			continue
		}
		path := filepath.Join(s.root, filepath.FromSlash(file))
		changed = append(changed, file)
		if err := os.WriteFile(path, out, 0o644); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// checkModuleDigests refuses a module source by digest that is not the project's release's digest at ModuleArtifact, as verify gives it.
func (s *pinSet) checkModuleDigests(tag string, verify release.Verifier) error {
	var wrong []string
	want := ""
	for _, p := range s.pins {
		if p.upstream != release.ModuleArtifact || !p.digest {
			continue
		}
		if want == "" {
			d, err := verify.Artifact(release.ModuleArtifact, tag)
			if err != nil {
				return fmt.Errorf("%s: the platform's OpenTofu modules, which the project pins by digest, are not verified: %w", tag, err)
			}
			want = d
		}
		text := string(s.files[p.file][p.start:p.end])
		if got := release.QueryValue(text, release.ModuleDigestKey); got != want {
			wrong = append(wrong, fmt.Sprintf("  %s: %s", p, got))
		}
	}
	if len(wrong) > 0 {
		return fmt.Errorf("the module sources name a digest that is not %s, the modules of %s, which the project pins; make them name it, then run update again:\n%s", want, tag, strings.Join(wrong, "\n"))
	}
	return nil
}
