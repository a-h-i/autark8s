// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
	"golang.org/x/sys/unix"
)

// devices are the values of QEMU's -device options.
func devices(args []string) []string {
	var out []string
	for i, arg := range args[:len(args)-1] {
		if arg == "-device" {
			out = append(out, args[i+1])
		}
	}
	return out
}

func TestTheVMShowsEachDriveAsAsked(t *testing.T) {
	drives := []protocol.Drive{
		{Type: protocol.DriveNVMe, CapacityGiB: 20, Model: "EXAMPLE NVME, 960GB", Serial: "S1"},
		{Type: protocol.DriveSSD, CapacityGiB: 20, Model: "EXAMPLE SSD", Serial: "S2"},
		{Type: protocol.DriveHDD, CapacityGiB: 20, Serial: "S3"},
	}
	for i := range 5 {
		drives = append(drives, protocol.Drive{Type: protocol.DriveHDD, CapacityGiB: 1, Serial: fmt.Sprintf("H%d", i)})
	}
	v := vm{ID: "srv-7f3a", Hardware: protocol.Hardware{MemoryMiB: 1024, Cores: 2, ThreadsPerCore: 1, Drives: drives, MAC: "02:00:00:00:00:01"}, DrivePath: func(i int) string { return fmt.Sprintf("/d/drive%d.raw", i) },
		Firmware: Firmware{Code: "/fw/code.fd"}, Vars: "/s/efivars.fd", Seed: "/s/seed.iso", Tap: "a8s3-h0",
		Console: "/s/console.log", QMP: "/r/srv-7f3a.qmp"}
	args := v.args()
	got := devices(args)
	want := []string{
		"nvme,drive=drive0,serial=S1,model=EXAMPLE NVME,, 960GB",
		"ide-hd,drive=drive1,bus=ide.0,rotation_rate=1,serial=S2,model=EXAMPLE SSD",
		"ide-hd,drive=drive2,bus=ide.1,rotation_rate=7200,serial=S3",
		"ide-hd,drive=drive3,bus=ide.2,rotation_rate=7200,serial=H0",
		"ide-hd,drive=drive4,bus=ide.3,rotation_rate=7200,serial=H1",
		"ide-hd,drive=drive5,bus=ide.4,rotation_rate=7200,serial=H2",
		"ide-hd,drive=drive6,bus=ide.5,rotation_rate=7200,serial=H3",
		"ahci,id=sata1",
		"ide-hd,drive=drive7,bus=sata1.0,rotation_rate=7200,serial=H4",
		"ide-cd,drive=seed,bus=sata1.1",
		"virtio-net-pci,netdev=uplink,mac=02:00:00:00:00:01",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("devices:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if joined := strings.Join(args, " "); strings.Contains(joined, "bootindex") || !strings.Contains(joined, "if=pflash,format=raw,unit=1,file=/s/efivars.fd") {
		t.Fatalf("arguments: %s", joined)
	}
}

func TestTheVMStateIsSystemds(t *testing.T) {
	for _, c := range []struct {
		load, active string
		want         protocol.VMState
	}{
		{"loaded", "active", protocol.VMRunning},
		{"loaded", "activating", protocol.VMStarting},
		{"loaded", "deactivating", protocol.VMStopping},
		{"loaded", "failed", protocol.VMFailed},
		{"loaded", "inactive", protocol.VMStopped},
		{"not-found", "inactive", protocol.VMStopped},
	} {
		if got := vmState(c.load, c.active); got != c.want {
			t.Errorf("%s %s: %s, not %s", c.load, c.active, got, c.want)
		}
	}
}

func TestAQMPSocketThatDoesNotAnswerFailsSoon(t *testing.T) {
	defer func(was time.Duration) { qmpTimeout = was }(qmpTimeout)
	qmpTimeout = 200 * time.Millisecond
	for name, serve := range map[string]func(net.Listener){
		"accepts and says nothing": func(l net.Listener) {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
			}
		},
		"held by another client": func(net.Listener) {},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "qmp") // a socket's path is short
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			path := filepath.Join(dir, "srv-0001.qmp")
			listener, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			go serve(listener)
			for verb, send := range map[string]func(context.Context, string) error{"shutdown": Systemd{}.Shutdown, "reset": Systemd{}.Reset} {
				began := time.Now()
				if err := send(context.Background(), path); err == nil || time.Since(began) > 2*time.Second {
					t.Fatalf("%s after %s: %v", verb, time.Since(began), err)
				}
			}
		})
	}
}

// qmpServer answers QMP on a socket as QEMU does, and sends each command it reads to commands.
func qmpServer(t *testing.T) (string, chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "qmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "srv-0001.qmp")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	commands := make(chan string, 16)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			fmt.Fprintln(conn, `{"QMP": {"version": {}, "capabilities": []}}`)
			decoder := json.NewDecoder(conn)
			for {
				var command struct {
					Execute string `json:"execute"`
				}
				if decoder.Decode(&command) != nil {
					break
				}
				commands <- command.Execute
				fmt.Fprintln(conn, `{"return": {}}`)
			}
			_ = conn.Close()
		}
	}()
	return path, commands
}

func TestResetAsksQEMUForAResetAndNotTheGuest(t *testing.T) {
	path, commands := qmpServer(t)
	if err := (Systemd{}).Reset(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if got := []string{<-commands, <-commands}; !slices.Equal(got, []string{"qmp_capabilities", "system_reset"}) {
		t.Fatalf("sent %v", got)
	}
}

func TestResetFailsWithoutAQMPSocketWhereShutdownHasNothingToDo(t *testing.T) {
	dir, err := os.MkdirTemp("", "qmp") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "srv-0001.qmp")
	if err := (Systemd{}).Shutdown(context.Background(), path); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if err := (Systemd{}).Reset(context.Background(), path); err == nil {
		t.Fatal("a reset without a QMP socket succeeded")
	}
}

// The stubs print lines of what QEMU 11.1, and a qemu-kvm 10.1 built without NVMe, print of their devices, and one that has
// IDE disks without the AHCI controller.
func TestDriveTypesAreThoseTheFirstQEMUInstalledMakes(t *testing.T) {
	dir := t.TempDir()
	full, trimmed, none, missing := filepath.Join(dir, "full"), filepath.Join(dir, "trimmed"), filepath.Join(dir, "none"), filepath.Join(dir, "missing")
	noAHCI := filepath.Join(dir, "no-ahci")
	sata := `name "ich9-ahci", bus PCI, alias "ahci"` + "\n" + `name "ide-hd", bus IDE, desc "virtual IDE disk"`
	for path, devices := range map[string]string{
		full:    `name "nvme", bus PCI, desc "Non-Volatile Memory Express"` + "\n" + `name "nvme-ns", bus nvme-bus, desc "Virtual NVMe namespace"` + "\n" + sata,
		trimmed: `name "nvme-ns", bus nvme-bus` + "\n" + sata,
		none:    `name "virtio-blk-pci", bus PCI, alias "virtio-blk"`,
		noAHCI:  `name "ide-hd", bus IDE, desc "virtual IDE disk"`,
	} {
		script := "#!/bin/sh\n[ \"$*\" = '-device help' ] || exit 1\ncat <<'END'\n" + devices + "\nEND\n"
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	installed := qemuPrograms
	t.Cleanup(func() { qemuPrograms = installed })
	for _, c := range []struct {
		programs []string
		types    []protocol.DriveType
	}{
		{[]string{full, trimmed}, []protocol.DriveType{protocol.DriveNVMe, protocol.DriveSSD, protocol.DriveHDD}},
		{[]string{missing, trimmed}, []protocol.DriveType{protocol.DriveSSD, protocol.DriveHDD}},
		{[]string{none}, nil},
		{[]string{noAHCI}, nil},
	} {
		qemuPrograms = c.programs
		if types, err := (Systemd{}).DriveTypes(context.Background()); err != nil || !slices.Equal(types, c.types) {
			t.Fatalf("%v: %v, %v", c.programs, types, err)
		}
	}
	qemuPrograms = []string{missing}
	var refused *protocol.Error
	if _, err := (Systemd{}).DriveTypes(context.Background()); !errors.As(err, &refused) || refused.Code != protocol.CodeUnsupported {
		t.Fatalf("with no QEMU: %v", err)
	}
	broken := filepath.Join(dir, "broken")
	if err := os.WriteFile(broken, []byte("#!/bin/sh\necho 'qemu-kvm: cannot open the module directory' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	qemuPrograms = []string{broken}
	if _, err := (Systemd{}).DriveTypes(context.Background()); !errors.As(err, &refused) || !strings.Contains(refused.Message, "cannot open the module directory") {
		t.Fatalf("with a QEMU that fails: %v", err)
	}
}

func TestKillCutsAUnitAtOnceThoughItIgnoresSIGTERMAndSIGABRT(t *testing.T) {
	if exec.Command("systemctl", "--user", "show-environment").Run() != nil {
		t.Skip("no systemd user session")
	}
	ctx := context.Background()
	u := fmt.Sprintf("autark8s-dev-test-%d.service", os.Getpid())
	t.Cleanup(func() {
		_ = exec.Command("systemctl", "--user", "kill", "--signal=SIGKILL", "--", u).Run()
		_ = systemctl(ctx, "stop", u)
		_ = systemctl(ctx, "reset-failed", u)
	})
	if err := runUnit(ctx, u, nil, []string{"/bin/sh", "-c", `trap "" TERM ABRT; exec sleep 300`}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if states, _ := (Systemd{}).States(ctx, []string{u}); states[u] == protocol.VMRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the unit did not start")
		}
	}
	began := time.Now()
	err := Systemd{}.Kill(ctx, u)
	states, _ := Systemd{}.States(ctx, []string{u})
	if err != nil || states[u] != protocol.VMStopped || time.Since(began) > 2*time.Second {
		t.Fatalf("after %s: %v, %s", time.Since(began), err, states[u])
	}
}

// testUnit names a unit of systemd for a test, which skips without a user session and forgets the unit at its end.
func testUnit(t *testing.T, name string) string {
	t.Helper()
	if exec.Command("systemctl", "--user", "show-environment").Run() != nil {
		t.Skip("no systemd user session")
	}
	u := fmt.Sprintf("autark8s-dev-test-%s-%d.service", name, os.Getpid())
	t.Cleanup(func() {
		_ = systemctl(context.Background(), "stop", u)
		_ = systemctl(context.Background(), "reset-failed", u)
	})
	return u
}

func TestAwaitAnswersWhatAUnitThatEndsSaidInItsLastRunAlone(t *testing.T) {
	ctx, u := context.Background(), testUnit(t, "ends")
	for _, said := range []string{"the first cause", "the second cause"} {
		if err := runUnit(ctx, u, nil, []string{"/bin/sh", "-c", "sleep 0.2; echo '" + said + "' >&2; exit 1"}); err != nil {
			t.Fatal(err)
		}
		err := Systemd{}.Await(ctx, u, filepath.Join(t.TempDir(), "none.qmp"))
		want := fmt.Sprintf("QEMU ended as %s started: %s (journalctl --user -u %s says more)", u, said, u)
		var failure *protocol.Error
		if !errors.As(err, &failure) || failure.Message != want {
			t.Fatalf("got %v, want %s", err, want)
		}
	}
}

func TestAwaitLeavesNoUnitWhoseQEMUNeverAnswered(t *testing.T) {
	limit := awaitLimit
	t.Cleanup(func() { awaitLimit = limit })
	for _, c := range []struct {
		name, want     string
		limit, request time.Duration
		ended          error
	}{
		{"at the limit", "did not answer within 300ms", 300 * time.Millisecond, time.Minute, nil},
		{"when the request ends first", "the request ended while", time.Minute, 300 * time.Millisecond, context.DeadlineExceeded},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := testUnit(t, "hangs")
			awaitLimit = c.limit
			if err := runUnit(context.Background(), u, nil, []string{"/bin/sleep", "300"}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), c.request)
			defer cancel()
			err := Systemd{}.Await(ctx, u, filepath.Join(t.TempDir(), "none.qmp"))
			if err == nil || !strings.Contains(err.Error(), c.want) || (c.ended != nil && !errors.Is(err, c.ended)) {
				t.Errorf("answered %v, want %q", err, c.want)
			}
			if states, err := (Systemd{}).States(context.Background(), []string{u}); states[u] != protocol.VMStopped {
				t.Errorf("the unit is left %s, %v", states[u], err)
			}
		})
	}
}

func TestAwaitTellsAQEMUThatRunsFromOneThatCannotOpenItsDrive(t *testing.T) {
	qemu, err := exec.LookPath("qemu-system-x86_64")
	if err != nil {
		t.Skip("qemu-system-x86_64 is not installed")
	}
	ctx, u, dir := context.Background(), testUnit(t, "qemu"), t.TempDir()
	drive, qmp := filepath.Join(dir, "drive0.raw"), filepath.Join(dir, "qmp")
	start := func() error {
		if err := runUnit(ctx, u, nil, []string{qemu, "-machine", "none", "-display", "none", "-nodefaults",
			"-drive", "file=" + drive + ",if=none,id=drive0,format=raw", "-qmp", "unix:" + qmp + ",server=on,wait=off"}); err != nil {
			t.Fatal(err)
		}
		return Systemd{}.Await(ctx, u, qmp)
	}
	if err := start(); err == nil || !strings.Contains(err.Error(), "Could not open '"+drive+"': No such file or directory") {
		t.Fatalf("without its drive: %v", err)
	}
	if err := os.WriteFile(drive, make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if err := start(); err != nil {
		t.Fatalf("with its drive: %v", err)
	}
	t.Logf("answered after %s", time.Since(began))
	if states, err := (Systemd{}).States(ctx, []string{u}); states[u] != protocol.VMRunning {
		t.Fatalf("after Await: %s, %v", states[u], err)
	}
}

func TestAProgramInAServersUnitCannotSetUpIoUring(t *testing.T) {
	if exec.Command("systemctl", "--user", "show-environment").Run() != nil {
		t.Skip("no systemd user session")
	}
	ctx := context.Background()
	u := fmt.Sprintf("autark8s-dev-test-uring-%d.service", os.Getpid())
	t.Cleanup(func() {
		_ = systemctl(ctx, "stop", u)
		_ = systemctl(ctx, "reset-failed", u)
	})
	out := filepath.Join(t.TempDir(), "errno")
	probe := fmt.Sprintf("IO_URING_PROBE=%s exec %s -test.run='^TestIoUringSetupProbe$'", out, os.Args[0])
	if err := runUnit(ctx, u, nil, []string{"/bin/sh", "-c", probe}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if got, err := os.ReadFile(out); err == nil && len(got) > 0 {
			if string(got) != syscall.ENOSYS.Error() {
				t.Fatalf("io_uring_setup in the unit: %s", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the probe in the unit wrote nothing")
		}
	}
}

// TestIoUringSetupProbe writes what io_uring_setup answers to the file IO_URING_PROBE names; it runs only inside a unit.
func TestIoUringSetupProbe(t *testing.T) {
	out := os.Getenv("IO_URING_PROBE")
	if out == "" {
		t.Skip("run by TestAProgramInAServersUnitCannotSetUpIoUring")
	}
	var params [120]byte
	fd, _, errno := syscall.Syscall(unix.SYS_IO_URING_SETUP, 1, uintptr(unsafe.Pointer(&params[0])), 0)
	answer := "ok"
	if errno != 0 {
		answer = errno.Error()
	} else {
		_ = syscall.Close(int(fd))
	}
	if err := os.WriteFile(out+".tmp", []byte(answer), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(out+".tmp", out); err != nil {
		t.Fatal(err)
	}
}

func TestACopyNeverReadsTheBackingFileAQcow2ImageNames(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	ctx := context.Background()
	dir := t.TempDir()
	private := filepath.Join(dir, "private")
	if err := os.WriteFile(private, bytes.Repeat([]byte("PRIVATE\n"), 1<<17), 0o600); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(dir, "image.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", "-b", private, "-F", "raw", image, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	drive := filepath.Join(dir, "drive.raw")
	if err := (QemuImg{}).CopyRaw(ctx, Image{Path: image, Format: "qcow2"}, drive); err != nil {
		t.Fatal(err)
	}
	if copied, _ := os.ReadFile(drive); len(copied) != 1<<20 || bytes.Contains(copied, []byte("PRIVATE")) {
		t.Fatal("the copy read the image's backing file")
	}
	raw := filepath.Join(dir, "raw.raw")
	if err := (QemuImg{}).CopyRaw(ctx, Image{Path: private, Format: "raw"}, raw); err != nil {
		t.Fatal(err)
	}
	if copied, _ := os.ReadFile(raw); !bytes.Equal(copied, bytes.Repeat([]byte("PRIVATE\n"), 1<<17)) {
		t.Fatal("a raw image was not copied as it is")
	}
}

func TestInspectReadsTheFileItOpened(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "image.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := (QemuImg{}).Inspect(ctx, fifo); code(err) != protocol.CodeInvalid {
		t.Fatalf("inspecting a FIFO: %v", err)
	}
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	image := filepath.Join(t.TempDir(), "image.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", image, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	read, err := (QemuImg{}).Inspect(ctx, image)
	if err != nil || read.Path != image || read.Format != "qcow2" || read.Size != 1<<20 {
		t.Fatalf("inspecting a qcow2 image: %+v, %v", read, err)
	}
}

func TestQemuImgAnswersTheRequestsEndWhenItIsCutOff(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	dir := t.TempDir()
	fifo := filepath.Join(dir, "image.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := (QemuImg{}).CopyRaw(ctx, Image{Path: fifo, Format: "raw"}, filepath.Join(dir, "drive.raw")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a copy cut off while qemu-img waits on its image: %v", err)
	}
	image := filepath.Join(dir, "image.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", image, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	for limit := 250 * time.Microsecond; ; limit += 250 * time.Microsecond {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		_, err := (QemuImg{}).Inspect(ctx, image)
		cancel()
		if err == nil {
			return
		}
		if !errors.Is(err, context.DeadlineExceeded) || limit > 5*time.Second {
			t.Fatalf("a read cut off after %v: %v", limit, err)
		}
	}
}

func TestInspectOpensNoFileAnImageNames(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	dir := t.TempDir()
	fifo := filepath.Join(dir, "named.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	vmdk := filepath.Join(dir, "image.vmdk")
	descriptor := "# Disk DescriptorFile\nversion=1\nCID=fffffffe\nparentCID=ffffffff\ncreateType=\"monolithicFlat\"\nRW 2048 FLAT \"" + fifo + "\" 0\n"
	if err := os.WriteFile(vmdk, []byte(descriptor), 0o600); err != nil {
		t.Fatal(err)
	}
	backed := filepath.Join(dir, "backed.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-u", "-f", "qcow2", "-b", fifo, "-F", "raw", backed, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	data := filepath.Join(dir, "data.raw")
	external := filepath.Join(dir, "external.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", "-o", "data_file="+data+",data_file_raw=on", external, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	if err := os.Remove(data); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(data, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]func(Image) bool{
		vmdk:     func(i Image) bool { return i.Format == "vmdk" },
		backed:   func(i Image) bool { return i.Format == "qcow2" && i.Backing == fifo },
		external: func(i Image) bool { return i.Format == "qcow2" && i.Specific.Data.DataFile == data },
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		read, err := (QemuImg{}).Inspect(ctx, path)
		cancel()
		if err != nil || !want(read) {
			t.Errorf("inspecting %s, which names a FIFO: %+v, %v", filepath.Base(path), read, err)
		}
	}
	e := &Engine{images: QemuImg{}, files: serverFiles{dir: filepath.Join(dir, "servers")}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.copyDrive(ctx, "srv-0001", vmdk, 1); fmt.Sprint(err) != "invalid: the image "+vmdk+" is vmdk, not qcow2 or raw" {
		t.Fatalf("a drive from a VMDK descriptor: %v", err)
	}
}

func TestAnImagesFormatIsNamedFromItsFirstBytes(t *testing.T) {
	lateDescriptor := "# " + strings.Repeat("x", 600) + "\nversion=1\n"
	vdi := make([]byte, 0x48)
	copy(vdi, "<<< Oracle VM VirtualBox Disk Image >>>\n")
	vdi[0x40], vdi[0x41], vdi[0x42], vdi[0x43] = 0x7f, 0x10, 0xda, 0xbe
	for head, want := range map[string]string{
		"QFI\xfb\x00\x00\x00\x03":                         "qcow2",
		"QFI\xfb\x00\x00\x00\x02":                         "qcow2",
		"QFI\xfb\x00\x00\x00\x01":                         "qcow",
		"QFI\xfb":                                         "raw",
		"KDMV\x01\x00\x00\x00":                            "vmdk",
		"# Disk DescriptorFile\n  \r\nversion=1\r\nCID=1": "vmdk",
		"# Disk DescriptorFile\n\nversion=1\n":            "raw",
		lateDescriptor:                                    "raw",
		"version=4\n":                                     "raw",
		string(vdi):                                       "vdi",
		"conectix\x00\x00":                                "vpc",
		"vhdxfile":                                        "vhdx",
		"QED\x00":                                         "qed",
		"LUKS\xba\xbe\x00\x02":                            "luks",
		"\xebc\x90 a boot sector":                         "raw",
		"":                                                "raw",
	} {
		if got := imageFormat([]byte(head)); got != want {
			t.Errorf("%q reads as %s, want %s", head, got, want)
		}
	}
}

func TestADrivesFormatIsReadFromTheImagesBytesNotItsName(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	dir := t.TempDir()
	raw := filepath.Join(dir, "raw.qcow2")
	if err := os.WriteFile(raw, bytes.Repeat([]byte("RAW BYTES\x00"), 1<<10), 0o600); err != nil {
		t.Fatal(err)
	}
	qcow2 := filepath.Join(dir, "qcow2.img")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", qcow2, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	e := &Engine{images: QemuImg{}, files: serverFiles{dir: filepath.Join(dir, "servers")}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for id, image := range map[string]string{"srv-0001": raw, "srv-0002": qcow2} {
		if err := e.copyDrive(ctx, id, image, 1); err != nil {
			t.Fatalf("a drive from %s: %v", filepath.Base(image), err)
		}
	}
	if head := firstBytes(t, e.files.drive("srv-0001", 0), 10<<10); !bytes.Equal(head, bytes.Repeat([]byte("RAW BYTES\x00"), 1<<10)) {
		t.Fatal("a raw image named .qcow2 was not copied as it is")
	}
	if head := firstBytes(t, e.files.drive("srv-0002", 0), 4); bytes.Equal(head, []byte("QFI\xfb")) {
		t.Fatal("a qcow2 image named .img was copied as raw")
	}
}

func TestCopyRawGivesQemuImgTheFormatItIsGiven(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	dir := t.TempDir()
	image := filepath.Join(dir, "image.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", image, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	to := filepath.Join(dir, "drive.raw")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := (QemuImg{}).CopyRaw(ctx, Image{Path: image, Format: "raw"}, to); err != nil {
		t.Fatal(err)
	}
	given, _ := os.ReadFile(image)
	if copied, _ := os.ReadFile(to); len(given) == 0 || !bytes.HasPrefix(copied, given) {
		t.Fatal("a qcow2 image given as raw was not copied byte for byte")
	}
}

func TestADriveIsNeverWrittenFromAQcow2ImagesExternalDataFile(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	dir := t.TempDir()
	private := filepath.Join(dir, "private")
	image := filepath.Join(dir, "image.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", "-o", "data_file="+private+",data_file_raw=on", image, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	if err := os.WriteFile(private, bytes.Repeat([]byte("PRIVATE\n"), 1<<17), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &Engine{images: QemuImg{}, files: serverFiles{dir: filepath.Join(dir, "servers")}}
	err := e.copyDrive(context.Background(), "srv-0001", image, 1)
	if code(err) != protocol.CodeInvalid || !strings.Contains(fmt.Sprint(err), "keeps its data in another file") {
		t.Fatalf("a drive from an image with an external data file: %v", err)
	}
	if _, err := os.Stat(e.files.drive("srv-0001", 0)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the drive was written: %v", err)
	}
}

func TestRawImageRefusesTextAndShortFiles(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	path := filepath.Join(t.TempDir(), "cloud.img")
	for reason, data := range map[string][]byte{
		"empty":                   nil,
		"shorter than one sector": {0x00},
		"text":                    []byte(`{"name":"` + strings.Repeat("a", 1024) + `"}`),
		"text/html":               []byte("<html>\xfc" + strings.Repeat("x", 2<<20)),
		"":                        append(make([]byte, 4096), bytes.Repeat([]byte{0xff}, 512)...),
	} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		e := Engine{images: QemuImg{}}
		err := e.intakeImage(t.Context(), path, filepath.Join(filepath.Dir(path), "drive.raw"), 1)
		if reason == "" {
			if err != nil {
				t.Error(err)
			}
		} else if code(err) != protocol.CodeInvalid || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), reason) {
			t.Errorf("expected refusal naming %s and %q, got %v", path, reason, err)
		}
	}
}

func TestQCOW2IntakeAllowsLeaksButRefusesDamage(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "cloud.qcow2")
	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2", "-o", "cluster_size=65536", path, "1M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
	const cluster = 65536
	// Count an unused fifth cluster in the first refcount block.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(5 * cluster); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte{0, 1}, 2*cluster+4*2); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := exec.Command("qemu-img", "check", "-q", path).Run(); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("expected leaked clusters: %v", err)
	}
	e := Engine{images: QemuImg{}}
	if err := e.intakeImage(t.Context(), path, filepath.Join(dir, "good.raw"), 1); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, cluster); err != nil {
		t.Fatal(err)
	}
	if err := e.firstRead(t.Context(), path, 1); code(err) != protocol.CodeInvalid {
		t.Fatalf("truncated image before recording: %v", err)
	}
	err = e.intakeImage(t.Context(), path, filepath.Join(dir, "bad.raw"), 1)
	if code(err) != protocol.CodeInvalid || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "damaged or was not closed cleanly") || !strings.Contains(err.Error(), "qemu-img check -r all") {
		t.Fatalf("truncated image: %v", err)
	}
}

func TestQCOW2CheckKeepsTheToolsDiagnostic(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	file, err := os.CreateTemp(t.TempDir(), "empty")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	err = checkQCOW2(t.Context(), file)
	if code(err) != protocol.CodeInternal || !strings.Contains(err.Error(), "qemu-img:") {
		t.Fatalf("check of an empty file: %v", err)
	}
}
