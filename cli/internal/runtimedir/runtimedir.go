// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package runtimedir owns the runtime folder: the one place a decrypted value is written, in memory only. On Linux it
// is XDG_RUNTIME_DIR on tmpfs. On macOS it is XDG_RUNTIME_DIR on a RAM disk, else the RAM disk at
// /Volumes/autark8s-runtime, which the CLI makes when it is missing.
package runtimedir

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"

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

// Cluster creates the folder of the project's cluster under autark8s/ in the runtime folder, and returns it.
func Cluster(ctx context.Context, env tool.Env, cluster string) (string, error) {
	dir, err := base(ctx, env)
	if err != nil {
		return "", err
	}
	return ProjectFolder(filepath.Join(dir, "autark8s"), env.Root(), cluster)
}

// ProjectFolder creates <ours>/<project-name>/<path-hash>/<cluster> for the project at root, each level its owner's alone,
// writes the project's path to <path-hash>/project.txt, and returns the folder.
func ProjectFolder(ours, root, cluster string) (string, error) {
	path, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	name := filepath.Join(ours, projectName(path))
	hash := filepath.Join(name, pathHash(path))
	dir := filepath.Join(hash, cluster)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for _, d := range []string{ours, name, hash, dir} {
		if err := os.Chmod(d, 0o700); err != nil {
			return "", err
		}
	}
	return dir, writeProjectFile(hash, path)
}

// projectName is the last part of path with every byte but an ASCII letter, a digit, `.`, `_` and `-` as `_`, at most 64 bytes.
func projectName(path string) string {
	const safe = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-"
	name := []byte(filepath.Base(path))
	for i, c := range name {
		if strings.IndexByte(safe, c) < 0 {
			name[i] = '_'
		}
	}
	return string(name[:min(len(name), 64)])
}

// pathHash is the first 16 hexadecimal digits of the SHA-256 of path.
func pathHash(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:8])
}

// writeProjectFile puts path in dir/project.txt as a new file renamed into place, since two commands can run at once.
func writeProjectFile(dir, path string) error {
	tmp, err := os.CreateTemp(dir, ".project.")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(path + "\n")
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "project.txt"))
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
	return dir, func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(notices, "could not remove %s, which holds decrypted files: remove it yourself: %v\n", dir, err)
		}
	}, nil
}

// Where is the runtime folder, and makes nothing. On macOS with no RAM disk yet, it is the RAM disk the first command
// that decrypts a file makes, and toMake is true.
func Where(ctx context.Context, env tool.Env) (dir string, toMake bool, err error) {
	dir, err = find(ctx, env)
	if errors.Is(err, errNoRAMDisk) {
		return ramDisk(), true, nil
	}
	return dir, false, err
}

// base gives Cluster the runtime folder; a test replaces it.
var base = findBase

// findBase is the runtime folder, made on macOS when there is none.
func findBase(ctx context.Context, env tool.Env) (string, error) {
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

var device = regexp.MustCompile(`^/dev/disk[0-9]+`)

// lockFile serialises the commands that would make the RAM disk, so two at once make one.
var lockFile = filepath.Join(os.TempDir(), "autark8s-ramdisk.lock")

// makeRAMDisk attaches a RAM disk, erases it as HFS+ named RAMDiskName, so macOS mounts it in /Volumes, and makes it its
// owner's alone, unless another command made it meanwhile. It needs no root, and lasts until a reboot or an eject.
func makeRAMDisk(ctx context.Context, env tool.Env) (string, error) {
	lock, err := os.OpenFile(lockFile, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", err
	}
	if dir, err := find(ctx, env); !errors.Is(err, errNoRAMDisk) {
		return dir, err
	}
	out, err := env.Output(ctx, nil, "diskutil", "image", "attach", "--noMount", fmt.Sprintf("ram://%d", ramDiskMiB*2048))
	if err != nil {
		return "", fmt.Errorf("make a RAM disk for decrypted files: %w", err)
	}
	dev := device.FindString(string(out))
	if dev == "" {
		return "", fmt.Errorf("make a RAM disk for decrypted files: diskutil named no disk: %s", strings.TrimSpace(string(out)))
	}
	if err := mount(ctx, env, dev); err != nil {
		env.Output(context.WithoutCancel(ctx), nil, "diskutil", "eject", dev)
		return "", fmt.Errorf("make a RAM disk for decrypted files: %w", err)
	}
	fmt.Fprintf(notices, "made a %d MiB RAM disk at %s for decrypted files: it lasts until a reboot, or `diskutil eject %s`\n", ramDiskMiB, ramDisk(), ramDisk())
	return ramDisk(), nil
}

// mount erases the attached disk dev so macOS mounts it at the RAM disk's folder, and makes the folder its owner's alone.
func mount(ctx context.Context, env tool.Env, dev string) error {
	if _, err := env.Output(ctx, nil, "diskutil", "erasevolume", "HFS+", RAMDiskName, dev); err != nil {
		return err
	}
	if !onRAMDisk(ctx, env, ramDisk()) {
		return fmt.Errorf("%s did not mount at %s", dev, ramDisk())
	}
	return os.Chmod(ramDisk(), 0o700)
}

// onRAMDisk says whether dir is on a disk attached from ram://.
func onRAMDisk(ctx context.Context, env tool.Env, dir string) bool {
	df, err := env.Output(ctx, nil, "df", "-P", "--", dir)
	if err != nil {
		return false
	}
	images, err := env.Output(ctx, nil, "hdiutil", "info")
	if err != nil {
		return false
	}
	dev := deviceOf(string(df))
	return dev != "" && ramDevices(string(images))[device.FindString(dev)]
}

// deviceOf is the device in `df -P` output for one folder, such as /dev/disk9s1, or "" when it is no disk.
func deviceOf(df string) string {
	lines := strings.Split(df, "\n")
	if len(lines) < 2 {
		return ""
	}
	dev, _, _ := strings.Cut(lines[1], " ")
	if device.FindString(dev) == "" {
		return ""
	}
	return dev
}

// ramDevices are the whole disks, such as /dev/disk9, that `hdiutil info` lists as attached from ram://.
func ramDevices(info string) map[string]bool {
	ram, devices := false, map[string]bool{}
	// Each attached image is a block: its image-path, then its devices.
	for _, line := range strings.Split(info, "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case strings.Trim(line, "=") == "":
			ram = false
		case fields[0] == "image-path":
			ram = len(fields) > 2 && strings.HasPrefix(fields[2], "ram://")
		case ram && device.MatchString(fields[0]):
			devices[device.FindString(fields[0])] = true
		}
	}
	return devices
}
