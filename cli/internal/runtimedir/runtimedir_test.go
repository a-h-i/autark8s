// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package runtimedir

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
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

// stub puts first on PATH a tool with the script as its body.
func stub(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, name), "#!/bin/sh\n"+script+"\n", 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func envOf(t *testing.T) tool.Env {
	t.Helper()
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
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
	stub(t, "findmnt", "echo tmpfs")
	ours := filepath.Join(run, "autark8s", "t")
	if err := os.MkdirAll(ours, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := Cluster(context.Background(), envOf(t), "t")
	if err != nil || dir != ours || mode(t, ours) != 0o700 || mode(t, filepath.Dir(ours)) != 0o700 {
		t.Errorf("%s, %v", dir, err)
	}
	if where, err := Where(context.Background(), envOf(t)); where != run || err != nil {
		t.Errorf("where: %s, %v", where, err)
	}

	disk := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", disk)
	stub(t, "findmnt", "echo ext4")
	if _, err := Cluster(context.Background(), envOf(t), "t"); err == nil || !strings.Contains(err.Error(), "is not on tmpfs") {
		t.Errorf("on a disk: %v", err)
	}
	if left, _ := os.ReadDir(disk); len(left) != 0 {
		t.Errorf("wrote on a disk: %v", left)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := Cluster(context.Background(), envOf(t), "t"); err == nil || !strings.Contains(err.Error(), "no findmnt") {
		t.Errorf("without findmnt: %v", err)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, err := Where(context.Background(), envOf(t)); err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR is not set") {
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
	was := volumes
	volumes = m.volumes
	t.Cleanup(func() { volumes = was })
	var notice bytes.Buffer
	notices = &notice
	t.Cleanup(func() { notices = os.Stderr })

	cases := "\"" + filepath.Join(m.volumes, RAMDiskName) + "\") [ -e " + m.attached + " ] && dev=/dev/disk9s1 ;;"
	for _, f := range ramFolders {
		cases += "\n  \"" + f + "\") dev=/dev/disk9s1 ;;"
	}
	stub(t, "df", "dev=/dev/disk1s1\ncase \"$3\" in\n  "+cases+"\nesac\necho Filesystem; echo \"$dev 1 1 1 1% $3\"")
	stub(t, "hdiutil", "echo 'image-path      : ram://131072'; echo /dev/disk9")
	stub(t, "diskutil", "echo \"$*\" >>"+m.log+"\ncase $1 in\n  image) echo '/dev/disk9   '; touch "+m.attached+" ;;\n  erasevolume) mkdir -p "+filepath.Join(m.volumes, "$3")+" ;;\nesac")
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
	dir, err := Cluster(context.Background(), envOf(t), "t")
	if err != nil || dir != filepath.Join(run, "autark8s", "t") || m.calls(t) != "" {
		t.Errorf("%s, %v, diskutil: %s", dir, err, m.calls(t))
	}
}

func TestOnMacOSTheCLIMakesTheRAMDiskOnceAndSaysSo(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	disk := filepath.Join(m.volumes, RAMDiskName)
	if where, err := Where(context.Background(), envOf(t)); err != nil || !strings.HasPrefix(where, disk+", a 64 MiB RAM disk") || m.calls(t) != "" {
		t.Errorf("before: %s, %v, diskutil: %s", where, err, m.calls(t))
	}

	var notice bytes.Buffer
	notices = &notice
	dir, err := Cluster(context.Background(), envOf(t), "t")
	if err != nil || dir != filepath.Join(disk, "autark8s", "t") || mode(t, disk) != 0o700 {
		t.Fatalf("%s, %v", dir, err)
	}
	if want := "image attach --noMount ram://131072\nerasevolume HFS+ autark8s-runtime /dev/disk9\n"; m.calls(t) != want {
		t.Errorf("diskutil: %q", m.calls(t))
	}
	if !strings.Contains(notice.String(), "made a 64 MiB RAM disk at "+disk) {
		t.Errorf("notice: %q", notice.String())
	}

	notice.Reset()
	if _, err := Cluster(context.Background(), envOf(t), "u"); err != nil || notice.Len() != 0 || strings.Count(m.calls(t), "attach") != 1 {
		t.Errorf("again: %v, %q, diskutil: %s", err, notice.String(), m.calls(t))
	}
	if where, err := Where(context.Background(), envOf(t)); err != nil || where != disk {
		t.Errorf("after: %s, %v", where, err)
	}
}

func TestOnMacOSAFolderInPlaceOfTheRAMDiskIsRefused(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	if err := os.Mkdir(filepath.Join(m.volumes, RAMDiskName), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Cluster(context.Background(), envOf(t), "t"); err == nil || !strings.Contains(err.Error(), "is not a RAM disk") || m.calls(t) != "" {
		t.Errorf("%v, diskutil: %s", err, m.calls(t))
	}
}

func TestOnMacOSAFailedEraseEjectsTheDisk(t *testing.T) {
	m := fakeMacOS(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	stub(t, "diskutil", "echo \"$*\" >>"+m.log+"\ncase $1 in\n  image) echo /dev/disk9 ;;\n  erasevolume) echo no >&2; exit 1 ;;\nesac")
	if _, err := Cluster(context.Background(), envOf(t), "t"); err == nil || !strings.HasSuffix(m.calls(t), "eject /dev/disk9\n") {
		t.Errorf("%v, diskutil: %s", err, m.calls(t))
	}
}

func TestOnlyADiskAttachedFromRAMIsARAMDisk(t *testing.T) {
	stub(t, "hdiutil", `cat <<'INFO'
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
		stub(t, "df", "echo Filesystem; echo '"+device+" 1 1 1 1% /x'")
		if got := onRAMDisk(context.Background(), envOf(t), "/x"); got != want {
			t.Errorf("%s: %v", device, got)
		}
	}
}
