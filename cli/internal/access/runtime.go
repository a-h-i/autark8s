// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package access

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// RuntimeDir creates $XDG_RUNTIME_DIR/autark8s/<cluster>, which only its owner can read, and returns it. Decrypted values are
// written only there, so it refuses a folder that isn't in memory: tmpfs, or a RAM disk on macOS.
func RuntimeDir(ctx context.Context, env tool.Env, cluster string) (string, error) {
	base := env.Get("XDG_RUNTIME_DIR")
	if base == "" {
		return "", errors.New("XDG_RUNTIME_DIR is not set")
	}
	check := onTmpfs
	if runtime.GOOS == "darwin" {
		check = onRAMDisk
	}
	if err := check(ctx, env, base); err != nil {
		return "", err
	}
	ours := filepath.Join(base, "autark8s")
	dir := filepath.Join(ours, cluster)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for _, d := range []string{ours, dir} {
		if err := os.Chmod(d, 0o700); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// Private creates a folder in the cluster's runtime folder for one run; remove deletes it and what it holds.
func Private(ctx context.Context, env tool.Env, cluster string) (dir string, remove func(), err error) {
	parent, err := RuntimeDir(ctx, env, cluster)
	if err != nil {
		return "", nil, err
	}
	if dir, err = os.MkdirTemp(parent, ".private."); err != nil {
		return "", nil, err
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}

func onTmpfs(ctx context.Context, env tool.Env, dir string) error {
	out, err := env.Output(ctx, nil, "findmnt", "-no", "FSTYPE", "--target", dir)
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("cannot tell whether XDG_RUNTIME_DIR (%s) is on tmpfs: no findmnt (util-linux). Decrypted credentials live only in memory", dir)
	}
	if strings.TrimSpace(string(out)) != "tmpfs" {
		return fmt.Errorf("XDG_RUNTIME_DIR (%s) is not on tmpfs", dir)
	}
	return nil
}

// onRAMDisk checks that dir is on a disk attached from ram://, as autark8s-ramdisk attaches one.
func onRAMDisk(ctx context.Context, env tool.Env, dir string) error {
	refused := fmt.Errorf("XDG_RUNTIME_DIR (%s) is not on a RAM disk: make one with autark8s-ramdisk, and set XDG_RUNTIME_DIR to the folder it prints", dir)
	df, err := env.Output(ctx, nil, "df", "-P", "--", dir)
	if err != nil {
		return refused
	}
	lines := strings.Split(string(df), "\n")
	if len(lines) < 2 {
		return refused
	}
	device, _, _ := strings.Cut(lines[1], " ")
	if !strings.HasPrefix(device, "/dev/disk") {
		return refused
	}
	whole := device
	if i := strings.LastIndex(device, "s"); i > len("/dev/dis") {
		whole = device[:i]
	}
	images, err := env.Output(ctx, nil, "hdiutil", "info")
	if err != nil {
		return refused
	}
	// Each attached image is a block: its image-path, then its devices.
	ram := false
	for _, line := range strings.Split(string(images), "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case strings.Trim(line, "=") == "":
			ram = false
		case fields[0] == "image-path":
			ram = len(fields) > 2 && strings.HasPrefix(fields[2], "ram://")
		case ram && (fields[0] == device || fields[0] == whole):
			return nil
		}
	}
	return refused
}
