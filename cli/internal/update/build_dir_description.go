// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// build_dir_description.go holds the step that rewrites what each cluster's main.tf says build_dir is.

package update

import (
	"io/fs"
	"os"
	"path"
)

// BuildDirDescription rewrites the description of build_dir in each cluster's main.tf, when its line is as the starter wrote it.
type BuildDirDescription struct{}

// Apply rewrites the lines and returns the files it changed.
func (BuildDirDescription) Apply(env Env) ([]string, error) {
	clusters, err := fs.Glob(os.DirFS(env.Root), "tofu/clusters/*")
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, dir := range clusters {
		rewrite := RenameText{Path: dir + "/main.tf", Pairs: [][2]string{{
			"\n  description = \"Folder on tmpfs for config ISOs ($XDG_RUNTIME_DIR/autark8s/" + path.Base(dir) + "/build).\"\n",
			"\n  description = \"Folder in memory for config ISOs: build/ in the cluster's runtime folder.\"\n",
		}}}
		files, err := rewrite.Apply(env)
		changed = append(changed, files...)
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}
