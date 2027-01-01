// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	miseFile = "mise.toml"
	lockFile = "mise.lock"
)

// Installed is a driver that is ready to run, and the pin that the project is to have for it.
type Installed struct {
	// Env is the project's environment, with the driver on its PATH.
	Env tool.Env
	// Pinned is the version of a new pin, as <major>.<minor>; empty for a driver that mise.toml pins already.
	Pinned string
	// Files are mise.toml and mise.lock as they are to be, by name; none when mise had the driver and there was nothing to lock.
	Files map[string][]byte
}

// miseTOML is what Install reads of mise.toml.
type miseTOML struct {
	Aliases map[string]any `toml:"tool_alias"`
	Tools   map[string]any `toml:"tools"`
}

// Install makes the driver ready to run. It pins one of the platform's drivers that mise.toml lacks, at its newest release, and calls
// starting before mise works on that. mise runs on a copy of the project's files, so nothing in the project changes.
func Install(ctx context.Context, env tool.Env, driver string, starting func()) (Installed, error) {
	name := Executable(driver)
	config, raw, err := readMise(env.Root())
	if err != nil {
		return Installed{}, err
	}
	_, pinned := config.Tools[name]
	published := slices.Contains(entail.PlatformDrivers(), driver)
	if pinned {
		if ready, err := onPath(ctx, env, env, name); err == nil && (!published || locked(ctx, env, name)) {
			return Installed{Env: ready}, nil
		}
	}
	switch {
	case !pinned && !published && env.Path(name) != name:
		return Installed{Env: env}, nil
	case !pinned && !published:
		return Installed{}, fmt.Errorf("%s is not installed: autark8s publishes %s, so pin a driver of your own in %s as %s and run `mise lock` and `mise install` first", name, strings.Join(entail.PlatformDrivers(), ", "), miseFile, name)
	case raw == nil:
		return Installed{}, fmt.Errorf("the project has no %s to pin %s in", miseFile, name)
	}
	lock, err := os.ReadFile(filepath.Join(env.Root(), lockFile))
	if errors.Is(err, os.ErrNotExist) {
		return Installed{}, fmt.Errorf("the project has no %s: run `autark8s doctor --fix`, which makes it, and then this again", lockFile)
	}
	if err != nil {
		return Installed{}, err
	}
	starting()
	stage, err := os.MkdirTemp("", "autark8s-mise-*")
	if err != nil {
		return Installed{}, err
	}
	defer os.RemoveAll(stage)
	if err := copyMise(env.Root(), stage, map[string][]byte{miseFile: raw, lockFile: lock}); err != nil {
		return Installed{}, err
	}
	// The project's own files are trusted once `mise env` has read them; the copy has to be as well.
	trusted := strings.Trim(env.Get("MISE_TRUSTED_CONFIG_PATHS")+string(os.PathListSeparator)+stage, string(os.PathListSeparator))
	staged := env.In(stage).With("MISE_TRUSTED_CONFIG_PATHS", trusted)
	done := Installed{Files: map[string][]byte{}}
	if !pinned {
		if done.Pinned, err = pin(ctx, staged, driver, config); err != nil {
			return Installed{}, fmt.Errorf("pin %s: %w", name, err)
		}
	}
	for _, args := range [][]string{{"lock", name}, {"install", "--locked", name}} {
		if _, err := staged.Output(ctx, nil, "mise", args...); err != nil {
			return Installed{}, fmt.Errorf("install %s: %w", name, err)
		}
	}
	if done.Env, err = onPath(ctx, staged, env, name); err != nil {
		return Installed{}, fmt.Errorf("install %s: %w", name, err)
	}
	for _, file := range []string{miseFile, lockFile} {
		if done.Files[file], err = os.ReadFile(filepath.Join(stage, file)); err != nil {
			return Installed{}, err
		}
	}
	return done, nil
}

// locked says whether mise.lock holds the installed driver: a locked install of one it lacks fails.
func locked(ctx context.Context, env tool.Env, name string) bool {
	_, err := env.Output(ctx, nil, "mise", "install", "--locked", name)
	return err == nil
}

// onPath is env with the driver that mise runs in the folder of at first on its PATH, where a shim of another project's can be.
func onPath(ctx context.Context, at, env tool.Env, name string) (tool.Env, error) {
	path, err := at.Output(ctx, nil, "mise", "which", name)
	if err != nil {
		return tool.Env{}, err
	}
	return env.With("PATH", filepath.Dir(strings.TrimSpace(string(path)))+string(os.PathListSeparator)+env.Get("PATH")), nil
}

func readMise(root string) (config miseTOML, raw []byte, err error) {
	raw, err = os.ReadFile(filepath.Join(root, miseFile))
	if errors.Is(err, os.ErrNotExist) {
		return config, nil, nil
	}
	if err == nil {
		err = toml.Unmarshal(raw, &config)
	}
	if err != nil {
		return config, nil, fmt.Errorf("%s: %w", miseFile, err)
	}
	return config, raw, nil
}

// copyMise gives stage what mise reads of the project at root: the files, a copy of .mise, and links to the rest.
func copyMise(root, stage string, files map[string][]byte) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		from, to := filepath.Join(root, entry.Name()), filepath.Join(stage, entry.Name())
		_, given := files[entry.Name()]
		switch {
		case given:
			err = os.WriteFile(to, files[entry.Name()], 0o600)
		case entry.Name() == ".mise":
			err = os.CopyFS(to, os.DirFS(from))
		default:
			err = os.Symlink(from, to)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// pin states the platform's driver in the mise.toml of env's folder, at its newest release, and gives the version it states.
func pin(ctx context.Context, env tool.Env, driver string, config miseTOML) (string, error) {
	name := Executable(driver)
	repository, _ := config.Aliases["autark8s"].(string)
	set := func(key, value string) error {
		_, err := env.Output(ctx, nil, "mise", "config", "set", "--file", miseFile, "--type", "string", key, value)
		return err
	}
	// mise reads no tool without a version, so that key is first.
	for _, entry := range [][2]string{
		{"tools." + name + ".version", "latest"},
		{"tools." + name + ".version_prefix", "adi/drivers/" + driver + "/v"},
		{"tools." + name + ".matching_regex", "^" + name + "-"},
		{"tool_alias." + name, cmp.Or(repository, "github:"+release.Repository)},
	} {
		if err := set(entry[0], entry[1]); err != nil {
			return "", err
		}
	}
	out, err := env.Output(ctx, nil, "mise", "latest", name)
	if err != nil {
		return "", err
	}
	newest := strings.TrimSpace(string(out))
	parts := strings.SplitN(newest, ".", 3)
	if len(parts) != 3 {
		return "", fmt.Errorf("mise gives %q as its newest release", newest)
	}
	version := parts[0] + "." + parts[1]
	return version, set("tools."+name+".version", version)
}
