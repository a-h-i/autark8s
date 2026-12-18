// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package runtimedir owns the runtime folder: the one place a decrypted value is written, in memory only. On Linux it
// is XDG_RUNTIME_DIR on tmpfs. On macOS it is XDG_RUNTIME_DIR on a RAM disk, else the RAM disk at
// /Volumes/autark8s-runtime, which the CLI makes when it is missing.
package runtimedir

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// RAMDiskName is the name of the RAM disk the CLI makes on macOS, and of its folder in /Volumes.
const RAMDiskName = "autark8s-runtime"

// ramDiskMiB is the size of the RAM disk the CLI makes.
const ramDiskMiB = 64

var (
	goos    = runtime.GOOS
	volumes = "/Volumes"
	// notices takes the line that says the CLI made the RAM disk.
	notices io.Writer = os.Stderr
)

// Cluster creates <runtime folder>/autark8s/<cluster>, which only its owner can read, and returns it.
func Cluster(ctx context.Context, env tool.Env, cluster string) (string, error) {
	base, err := base(ctx, env)
	if err != nil {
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
	parent, err := Cluster(ctx, env, cluster)
	if err != nil {
		return "", nil, err
	}
	if dir, err = os.MkdirTemp(parent, ".private."); err != nil {
		return "", nil, err
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}

// Where says where decrypted files go, and makes nothing: the folder, or why there is none. On macOS with no RAM disk
// yet, it names the one the CLI would make.
func Where(ctx context.Context, env tool.Env) (string, error) {
	dir, err := find(ctx, env)
	if errors.Is(err, errNoRAMDisk) {
		return fmt.Sprintf("%s, a %d MiB RAM disk the first command that decrypts a file makes", ramDisk(), ramDiskMiB), nil
	}
	return dir, err
}

// base is the runtime folder, made on macOS when there is none.
func base(ctx context.Context, env tool.Env) (string, error) {
	dir, err := find(ctx, env)
	if errors.Is(err, errNoRAMDisk) {
		return makeRAMDisk(ctx, env)
	}
	return dir, err
}

var errNoRAMDisk = errors.New("no RAM disk")

// find is the runtime folder that exists: XDG_RUNTIME_DIR on tmpfs on Linux. On macOS, XDG_RUNTIME_DIR on a RAM disk, else the CLI's RAM
// disk; errNoRAMDisk when neither is attached.
func find(ctx context.Context, env tool.Env) (string, error) {
	if goos != "darwin" {
		return linux(ctx, env)
	}
	if dir := env.Get("XDG_RUNTIME_DIR"); dir != "" && onRAMDisk(ctx, env, dir) {
		return dir, nil
	}
	if onRAMDisk(ctx, env, ramDisk()) {
		return ramDisk(), nil
	}
	if _, err := os.Lstat(ramDisk()); err == nil {
		return "", fmt.Errorf("%s is not a RAM disk, and decrypted files go only on one: eject or remove it, and the next command makes the RAM disk there", ramDisk())
	}
	return "", errNoRAMDisk
}

func ramDisk() string { return filepath.Join(volumes, RAMDiskName) }

func linux(ctx context.Context, env tool.Env) (string, error) {
	dir := env.Get("XDG_RUNTIME_DIR")
	if dir == "" {
		return "", errors.New("XDG_RUNTIME_DIR is not set")
	}
	out, err := env.Output(ctx, nil, "findmnt", "-no", "FSTYPE", "--target", dir)
	if errors.Is(err, exec.ErrNotFound) {
		return "", fmt.Errorf("cannot tell whether XDG_RUNTIME_DIR (%s) is on tmpfs: no findmnt (util-linux). Decrypted credentials live only in memory", dir)
	}
	if strings.TrimSpace(string(out)) != "tmpfs" {
		return "", fmt.Errorf("XDG_RUNTIME_DIR (%s) is not on tmpfs", dir)
	}
	return dir, nil
}

var device = regexp.MustCompile(`/dev/disk[0-9]+`)

// makeRAMDisk attaches a RAM disk, erases it as HFS+ named RAMDiskName, so macOS mounts it in /Volumes, and makes it its owner's alone. It
// needs no root, and lasts until a reboot or an eject.
func makeRAMDisk(ctx context.Context, env tool.Env) (string, error) {
	out, err := env.Output(ctx, nil, "diskutil", "image", "attach", "--noMount", fmt.Sprintf("ram://%d", ramDiskMiB*2048))
	if err != nil {
		return "", fmt.Errorf("make a RAM disk for decrypted files: %w", err)
	}
	dev := device.FindString(string(out))
	if dev == "" {
		return "", fmt.Errorf("make a RAM disk for decrypted files: diskutil named no disk: %s", strings.TrimSpace(string(out)))
	}
	if _, err := env.Output(ctx, nil, "diskutil", "erasevolume", "HFS+", RAMDiskName, dev); err != nil {
		env.Output(context.WithoutCancel(ctx), nil, "diskutil", "eject", dev)
		return "", fmt.Errorf("make a RAM disk for decrypted files: %w", err)
	}
	if err := os.Chmod(ramDisk(), 0o700); err != nil {
		return "", err
	}
	fmt.Fprintf(notices, "made a %d MiB RAM disk at %s for decrypted files: it lasts until a reboot, or `diskutil eject %s`\n", ramDiskMiB, ramDisk(), ramDisk())
	return ramDisk(), nil
}

// onRAMDisk says whether dir is on a disk attached from ram://.
func onRAMDisk(ctx context.Context, env tool.Env, dir string) bool {
	df, err := env.Output(ctx, nil, "df", "-P", "--", dir)
	if err != nil {
		return false
	}
	lines := strings.Split(string(df), "\n")
	if len(lines) < 2 {
		return false
	}
	dev, _, _ := strings.Cut(lines[1], " ")
	if !strings.HasPrefix(dev, "/dev/disk") {
		return false
	}
	whole := dev
	if i := strings.LastIndex(dev, "s"); i > len("/dev/dis") {
		whole = dev[:i]
	}
	images, err := env.Output(ctx, nil, "hdiutil", "info")
	if err != nil {
		return false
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
		case ram && (fields[0] == dev || fields[0] == whole):
			return true
		}
	}
	return false
}
