// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package check

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func topologySchema(ctx context.Context, env tool.Env) error {
	paths, err := schemaFiles(ctx, env)
	if err != nil {
		return err
	}
	var problems []string
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(env.Root(), path))
		if err == nil {
			_, err = topology.Validate(path, raw)
		}
		if err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

func schemaFiles(ctx context.Context, env tool.Env) ([]string, error) {
	var paths []string
	root := env.Root()
	if env.Command(ctx, "git", "-C", root, "rev-parse", "--is-inside-work-tree").Run() == nil {
		out, err := env.Command(ctx, "git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
		if err != nil {
			return nil, fmt.Errorf("list project files: %w", err)
		}
		for path := range strings.SplitSeq(string(out), "\x00") {
			if !topology.SchemaFile(path) {
				continue
			}
			info, err := os.Stat(filepath.Join(root, path))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if info.Mode().IsRegular() {
				paths = append(paths, path)
			}
		}
		slices.Sort(paths)
		return slices.Compact(paths), nil
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if path == filepath.Join(root, ".git") && d.IsDir() {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.Type().IsRegular() && topology.SchemaFile(rel) {
			paths = append(paths, rel)
		}
		return nil
	})
	return paths, err
}
