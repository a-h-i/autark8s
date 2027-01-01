// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// providers.go gives each cluster's OpenTofu root the versions of the providers that the release's modules pin.

package update

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// moveProviders sets the providers of a new root in versions.tf and the lock file of each cluster whose modules the update moves.
// The modules pin exact versions, so a root on others can't be initialised, whether they are older or newer.
func (r raiseVersions) moveProviders(env Env) ([]string, error) {
	pins, err := readPins(env.Root)
	if err != nil {
		return nil, err
	}
	var roots, changed []string
	for _, p := range pins.pins {
		if p.upstream == release.ModuleArtifact {
			roots = unionOf(roots, []string{path.Dir(p.file)})
		}
	}
	for _, root := range roots {
		cluster, ok := topology.TofuCluster(root)
		if !ok {
			continue
		}
		wrote, err := r.moveRoot(env, root, cluster)
		changed = append(changed, wrote...)
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// moveRoot moves the providers of the cluster's root, in both of its files or in neither.
func (r raiseVersions) moveRoot(env Env, root, cluster string) ([]string, error) {
	move, err := tofu.MoveProviders(env.Root, cluster, project.ProviderLock())
	if err != nil {
		return nil, err
	}
	perms := map[string]os.FileMode{}
	for _, f := range move.Files {
		info, err := os.Stat(filepath.Join(env.Root, filepath.FromSlash(f.Rel)))
		if os.IsNotExist(err) {
			// A lock file git ignores is not the project's: tofu init makes it on each machine.
			if ignored, err := ignoredOutput(env.Root, f.Rel); err != nil {
				return nil, err
			} else if !ignored {
				perms[f.Rel] = 0o644
			}
			continue
		} else if err != nil {
			return nil, err
		}
		perms[f.Rel] = info.Mode().Perm()
		ours, err := r.mayWrite(env.Root, f.Rel)
		if err != nil {
			return nil, err
		}
		if !ours {
			move.Left = "git does not track " + path.Base(f.Rel)
		}
	}
	initialise := "`tofu -chdir=" + root + " init -backend=false`"
	if move.Left != "" {
		fmt.Fprintf(env.Out, "left the providers in %s as they are: %s; the modules need %s: set them there, take their entries out of %s/.terraform.lock.hcl, and run %s\n",
			root, move.Left, strings.Join(move.Behind, ", "), root, initialise)
		return nil, nil
	}
	var changed []string
	for _, f := range move.Files {
		perm, ok := perms[f.Rel]
		if !ok {
			continue
		}
		if err := r.write(env.Root, f.Rel, []byte(f.Text), perm); err != nil {
			return changed, err
		}
		changed = append(changed, f.Rel)
	}
	if len(move.Unlocked) > 0 {
		fmt.Fprintf(env.Out, "%s/.terraform.lock.hcl does not lock %s: run %s and commit the file\n", root, strings.Join(move.Unlocked, ", "), initialise)
	}
	return changed, nil
}
