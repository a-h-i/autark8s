// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package runtimedir

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

// isClusterFolder says whether dir is a folder of the cluster, two levels of a project below autark8s in base.
func isClusterFolder(dir, base, cluster string) bool {
	ok, err := filepath.Match(filepath.Join(base, "autark8s", "*", "*", cluster), dir)
	return ok && err == nil
}

func on(t *testing.T, system string) {
	t.Helper()
	was := goos
	goos = system
	t.Cleanup(func() { goos = was })
}

func TestOnLinuxTheFolderIsTheOwnersAloneAndOnTmpfs(t *testing.T) {
	on(t, "linux")
	run := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", run)
	tooltest.Stub(t, "findmnt", "echo tmpfs")
	dir, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t")
	if err != nil || !isClusterFolder(dir, run, "t") {
		t.Errorf("%s, %v", dir, err)
	}

	disk := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", disk)
	tooltest.Stub(t, "findmnt", "echo ext4")
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err == nil || !strings.Contains(err.Error(), "is not on tmpfs") {
		t.Errorf("on a disk: %v", err)
	}
	if left, _ := os.ReadDir(disk); len(left) != 0 {
		t.Errorf("wrote on a disk: %v", left)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err == nil || !strings.Contains(err.Error(), "no findmnt") {
		t.Errorf("without findmnt: %v", err)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR is not set") {
		t.Errorf("unset: %v", err)
	}
}

// macOS makes the stubs answer as macOS does: df names /dev/disk9 for the folders in ramFolders, and hdiutil lists
// disk9 as attached from ram:// when attached exists. diskutil attaches disk9 and records its calls in a log.
type macOS struct {
	volumes, attached, log string
}

func fakeMacOS(t *testing.T, ramFolders ...string) macOS {
	t.Helper()
	on(t, "darwin")
	m := macOS{volumes: t.TempDir(), log: filepath.Join(t.TempDir(), "log")}
	m.attached = filepath.Join(t.TempDir(), "attached")
	was, wasLock := volumes, lockFile
	volumes, lockFile = m.volumes, filepath.Join(t.TempDir(), "lock")
	t.Cleanup(func() { volumes, lockFile = was, wasLock })
	var notice bytes.Buffer
	notices = &notice
	t.Cleanup(func() { notices = os.Stderr })

	cases := "\"" + filepath.Join(m.volumes, RAMDiskName) + "\") [ -e " + m.attached + " ] && dev=/dev/disk9s1 ;;"
	for _, f := range ramFolders {
		cases += "\n  \"" + f + "\") dev=/dev/disk9s1 ;;"
	}
	tooltest.Stub(t, "df", "dev=/dev/disk1s1\ncase \"$3\" in\n  "+cases+"\nesac\necho Filesystem; echo \"$dev 1 1 1 1% $3\"")
	tooltest.Stub(t, "hdiutil", "echo 'image-path      : ram://131072'; echo /dev/disk9")
	tooltest.Stub(t, "diskutil", "echo \"$*\" >>"+m.log+"\ncase $1 in\n  image) echo '/dev/disk9   '; touch "+m.attached+" ;;\n  erasevolume) mkdir -p "+filepath.Join(m.volumes, "$3")+" ;;\nesac")
	return m
}

func (m macOS) calls(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(m.log)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestOnMacOSARAMDiskInXDGRuntimeDirIsUsed(t *testing.T) {
	run := t.TempDir()
	m := fakeMacOS(t, run)
	t.Setenv("XDG_RUNTIME_DIR", run)
	dir, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t")
	if err != nil || !isClusterFolder(dir, run, "t") || m.calls(t) != "" {
		t.Errorf("%s, %v, diskutil: %s", dir, err, m.calls(t))
	}
}

func TestOnMacOSTheCLIMakesTheRAMDiskItsOwnersAloneAndSaysSo(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	var notice bytes.Buffer
	notices = &notice
	disk := filepath.Join(m.volumes, RAMDiskName)
	dir, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t")
	if err != nil || !isClusterFolder(dir, disk, "t") || mode(t, disk) != 0o700 {
		t.Fatalf("%s, %v", dir, err)
	}
	if want := "image attach --noMount ram://131072\nerasevolume HFS+ autark8s-runtime /dev/disk9\n"; m.calls(t) != want {
		t.Errorf("diskutil: %q", m.calls(t))
	}
	if !strings.Contains(notice.String(), "made a 64 MiB RAM disk at "+disk) {
		t.Errorf("notice: %q", notice.String())
	}
}

func TestOnMacOSTheNextCommandUsesTheRAMDiskQuietly(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err != nil {
		t.Fatal(err)
	}
	var notice bytes.Buffer
	notices = &notice
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "u"); err != nil || notice.Len() != 0 || strings.Count(m.calls(t), "attach") != 1 {
		t.Errorf("%v, %q, diskutil: %s", err, notice.String(), m.calls(t))
	}
}

func TestOnMacOSTwoCommandsAtOnceMakeOneRAMDisk(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	env := tooltest.Env(t, t.TempDir())
	errs := make(chan error, 2)
	for _, c := range []string{"t", "u"} {
		go func() {
			_, err := Cluster(context.Background(), env, c)
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if n := strings.Count(m.calls(t), "attach"); n != 1 {
		t.Errorf("attached %d disks: %s", n, m.calls(t))
	}
}

func TestOnMacOSADiskWhoseFolderIsNotWhereItShouldBeIsEjected(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	// macOS names a second volume of the same name "autark8s-runtime 1".
	tooltest.Stub(t, "diskutil", "echo \"$*\" >>"+m.log+"\ncase $1 in\n  image) echo /dev/disk9; touch "+m.attached+" ;;\n  erasevolume) mkdir -p '"+filepath.Join(m.volumes, RAMDiskName+" 1")+"' ;;\nesac")
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err == nil || !strings.HasSuffix(m.calls(t), "eject /dev/disk9\n") {
		t.Errorf("%v, diskutil: %s", err, m.calls(t))
	}
}

func TestOnMacOSAFolderInPlaceOfTheRAMDiskIsRefused(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	if err := os.Mkdir(filepath.Join(m.volumes, RAMDiskName), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err == nil || !strings.Contains(err.Error(), "is not a RAM disk") || m.calls(t) != "" {
		t.Errorf("%v, diskutil: %s", err, m.calls(t))
	}
}

func TestOnMacOSAFailedEraseEjectsTheDisk(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	tooltest.Stub(t, "diskutil", "echo \"$*\" >>"+m.log+"\ncase $1 in\n  image) echo /dev/disk9 ;;\n  erasevolume) echo no >&2; exit 1 ;;\nesac")
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err == nil || !strings.HasSuffix(m.calls(t), "eject /dev/disk9\n") {
		t.Errorf("%v, diskutil: %s", err, m.calls(t))
	}
}

func TestOnlyADiskAttachedFromRAMIsARAMDisk(t *testing.T) {
	tooltest.Stub(t, "hdiutil", `cat <<'INFO'
framework : 1
================================================
image-path      : /Users/a/file.dmg
/dev/disk4          GUID_partition_scheme
/dev/disk4s1        Apple_HFS    /Volumes/file
================================================
image-path      : ram://131072
/dev/disk5          /Volumes/ram
INFO`)
	for device, want := range map[string]bool{"/dev/disk5": true, "/dev/disk5s1": true, "/dev/disk4s1": false, "/dev/disk1s1": false, "tmpfs": false} {
		tooltest.Stub(t, "df", "echo Filesystem; echo '"+device+" 1 1 1 1% /x'")
		if got := onRAMDisk(context.Background(), tooltest.Env(t, t.TempDir()), "/x"); got != want {
			t.Errorf("%s: %v", device, got)
		}
	}
}

func TestWhereNamesTheFolderAndMakesNothing(t *testing.T) {
	on(t, "linux")
	run := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", run)
	tooltest.Stub(t, "findmnt", "echo tmpfs")
	if dir, toMake, err := Where(context.Background(), tooltest.Env(t, t.TempDir())); dir != run || toMake || err != nil {
		t.Errorf("linux: %s, %v, %v", dir, toMake, err)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, _, err := Where(context.Background(), tooltest.Env(t, t.TempDir())); err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR is not set") {
		t.Errorf("unset: %v", err)
	}

	m := fakeMacOS(t)
	disk := filepath.Join(m.volumes, RAMDiskName)
	if dir, toMake, err := Where(context.Background(), tooltest.Env(t, t.TempDir())); dir != disk || !toMake || err != nil || m.calls(t) != "" {
		t.Errorf("macOS before: %s, %v, %v, diskutil: %s", dir, toMake, err, m.calls(t))
	}
	if _, err := Cluster(context.Background(), tooltest.Env(t, t.TempDir()), "t"); err != nil {
		t.Fatal(err)
	}
	if dir, toMake, err := Where(context.Background(), tooltest.Env(t, t.TempDir())); dir != disk || toMake || err != nil {
		t.Errorf("macOS after: %s, %v, %v", dir, toMake, err)
	}
}

// inTemp makes base return a temporary folder, and returns it.
func inTemp(t *testing.T) string {
	t.Helper()
	dir, was := t.TempDir(), base
	base = func(context.Context, tool.Env) (string, error) { return dir, nil }
	t.Cleanup(func() { base = was })
	return dir
}

// project makes a folder called name in a folder of its own, and returns its path with the links resolved.
func project(t *testing.T, name string) string {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(parent, name)
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// folderOf is what Cluster gives the cluster demo of the project at root.
func folderOf(t *testing.T, root string) string {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := Cluster(context.Background(), env, "demo")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func projectFile(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(dir), "project.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTwoProjectsNeverShareAClustersFolder(t *testing.T) {
	inTemp(t)
	one, two := project(t, "my-project"), project(t, "my-project")
	if a, b := folderOf(t, one), folderOf(t, two); a == b {
		t.Errorf("both in %s", a)
	}

	link := filepath.Join(t.TempDir(), "my-project")
	if err := os.Symlink(one, link); err != nil {
		t.Fatal(err)
	}
	first := folderOf(t, link)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(two, link); err != nil {
		t.Fatal(err)
	}
	if second := folderOf(t, link); first != folderOf(t, one) || second != folderOf(t, two) {
		t.Errorf("through the link: %s, then %s", first, second)
	}
}

func TestTheFolderNamesItsProject(t *testing.T) {
	run := inTemp(t)
	root := project(t, "my-project")
	link := filepath.Join(t.TempDir(), "other-name")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	dir := folderOf(t, link)
	sum := sha256.Sum256([]byte(root))
	if want := filepath.Join(run, "autark8s", "my-project", hex.EncodeToString(sum[:])[:16], "demo"); dir != want {
		t.Errorf("%s, want %s", dir, want)
	}
	if got := projectFile(t, dir); got != root+"\n" {
		t.Errorf("project.txt: %q", got)
	}
}

func TestEveryLevelOfTheFolderIsTheOwnersAlone(t *testing.T) {
	run := inTemp(t)
	root := project(t, "my-project")
	dir := folderOf(t, root)
	levels := []string{dir, filepath.Dir(dir), filepath.Dir(filepath.Dir(dir)), filepath.Join(run, "autark8s")}
	file := filepath.Join(filepath.Dir(dir), "project.txt")
	for _, path := range append(levels, file) {
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	folderOf(t, root)
	for _, level := range levels {
		if mode(t, level) != 0o700 {
			t.Errorf("%s: %o", level, mode(t, level))
		}
	}
	if mode(t, file) != 0o600 {
		t.Errorf("project.txt: %o", mode(t, file))
	}
	if left, err := os.ReadDir(filepath.Dir(dir)); err != nil || len(left) != 2 {
		t.Errorf("beside the cluster's folder: %v, %v", left, err)
	}
}

func TestTheProjectNameIsSafeInAPath(t *testing.T) {
	for path, want := range map[string]string{
		"/home/user/my-project":                 "my-project",
		"/home/user/v1.2_b":                     "v1.2_b",
		"/home/user/a b:c;d,e":                  "a_b_c_d_e",
		"/home/user/项目":                         "______",
		"/home/user/" + strings.Repeat("a", 65): strings.Repeat("a", 64),
		"/home/user/" + strings.Repeat("é", 40): strings.Repeat("_", 64),
		"/":                                     "_",
	} {
		if got := projectName(path); got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
}

func TestThePathHashIsTheStartOfThePathsSHA256(t *testing.T) {
	if got := pathHash("/home/user/my-project"); got != "c7e2f75b53b97886" {
		t.Errorf("%s", got)
	}
}
