// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Machines starts and stops the servers' VMs, each a user unit of systemd that runs QEMU.
type Machines interface {
	// DriveTypes are the drives the QEMU that Start runs can give a VM.
	DriveTypes(ctx context.Context) ([]protocol.DriveType, error)
	// Start runs QEMU with args as a unit inside a namespace's network; a failed unit of that name is forgotten first.
	Start(ctx context.Context, unit string, in Entry, args []string) error
	// Await waits until a started unit's QEMU answers on its QMP socket, which it does once it has opened all it was
	// given; when the unit ends first, it fails with what QEMU said. A unit that has not answered when the wait ends is
	// killed.
	Await(ctx context.Context, unit, qmp string) error
	// States reads each unit's state now; a unit systemd does not hold is stopped.
	States(ctx context.Context, units []string) (map[string]protocol.VMState, error)
	// Shutdown asks a VM's guest to shut down through its QMP socket; a VM that does not run is left alone.
	Shutdown(ctx context.Context, qmp string) error
	// Reset resets a running VM in place through its QMP socket, as a hardware reset does; it fails when the socket
	// is missing or does not answer.
	Reset(ctx context.Context, qmp string) error
	// Kill stops a unit at once, as cutting the power does, and forgets it.
	Kill(ctx context.Context, unit string) error
}

// unit is the user unit of systemd that runs a server's VM.
func unit(id string) string { return "autark8s-dev-" + id + ".service" }

// vms runs servers' VMs by server ID over Machines: it names their units and QMP sockets, and holds how a VM is
// stopped and reset.
type vms struct {
	machines Machines
	files    serverFiles
	firmware []Firmware
	// stopLimit is how long a stop waits for the guest to shut down before it cuts the power.
	stopLimit time.Duration
}

// stopPoll is how often a stop reads whether the guest has shut down.
const stopPoll = 250 * time.Millisecond

// killTimeout bounds what ends a unit and records it, apart from the request's own time.
const killTimeout = 30 * time.Second

// States reads each server's VM state now, by ID.
func (v vms) States(ctx context.Context, ids []string) (map[string]protocol.VMState, error) {
	units := make([]string, len(ids))
	for i, id := range ids {
		units[i] = unit(id)
	}
	byUnit, err := v.machines.States(ctx, units)
	if err != nil {
		return nil, err
	}
	states := make(map[string]protocol.VMState, len(ids))
	for _, id := range ids {
		states[id] = byUnit[unit(id)]
	}
	return states, nil
}

// Start starts a server's VM on its files, with the firmware its variables were made from, on its uplink's tap
// inside its namespace's network, and returns once its QEMU runs. It marks the start in the console log.
func (v vms) Start(ctx context.Context, id string, hardware protocol.Hardware, tap string, in Entry) error {
	vars, err := os.Stat(v.files.vars(id))
	if err != nil {
		return fail(protocol.CodeConflict, "server %s lacks its firmware variables: %v", id, err)
	}
	firmware, err := firmwareFor(v.firmware, vars.Size())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(v.files.runtime, 0o700); err != nil {
		return err
	}
	machine := vm{
		ID:        id,
		Hardware:  hardware,
		Firmware:  firmware,
		Vars:      v.files.vars(id),
		DrivePath: func(i int) string { return v.files.drive(id, i) },
		Seed:      v.files.seed(id),
		Tap:       tap,
		Console:   v.files.console(id),
		QMP:       v.files.qmp(id),
	}
	if err := v.files.markStart(id, time.Now()); err != nil {
		return err
	}
	if err := v.machines.Start(ctx, unit(id), in, machine.args()); err != nil {
		return err
	}
	return v.machines.Await(ctx, unit(id), v.files.qmp(id))
}

// Stop asks one guest to shut down and cuts power on timeout or a failed request.
func (v vms) Stop(ctx context.Context, id string) error {
	ids := []string{id}
	states, err := v.States(ctx, ids)
	if err != nil {
		return err
	}
	if states[id] == protocol.VMStopped || states[id] == protocol.VMFailed {
		return v.cut(ctx, ids, states)
	}
	if err := v.machines.Shutdown(ctx, v.files.qmp(id)); err != nil {
		log.Printf("server %s: its guest could not be asked to shut down, so its power is cut: %v", id, err)
		return v.cut(ctx, ids, states)
	}
	deadline := time.Now().Add(v.stopLimit)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(stopPoll):
		}
		if latest, err := v.States(ctx, ids); err == nil {
			states = latest
			if states[id] == protocol.VMStopped || states[id] == protocol.VMFailed {
				break
			}
		}
	}
	return v.cut(ctx, ids, states)
}

// Cut cuts the power of each server whose VM runs, and forgets a failed one.
func (v vms) Cut(ctx context.Context, ids []string) error {
	states, err := v.States(ctx, ids)
	if err != nil {
		return err
	}
	return v.cut(ctx, ids, states)
}

func (v vms) cut(ctx context.Context, ids []string, states map[string]protocol.VMState) error {
	cut, cancel := context.WithTimeout(context.WithoutCancel(ctx), killTimeout)
	defer cancel()
	var failed []error
	for _, id := range ids {
		if s := states[id]; s != protocol.VMStopped && s != "" {
			if err := v.machines.Kill(cut, unit(id)); err != nil {
				log.Printf("server %s: its power could not be cut: %v", id, err)
				failed = append(failed, err)
			}
		}
	}
	return errors.Join(failed...)
}

// Reset resets a server's running VM without asking its guest, as a hardware reset does: in place through its QMP
// socket, or when that fails, by cutting its power and starting it again with startAgain.
func (v vms) Reset(ctx context.Context, id string, startAgain func(context.Context) error) error {
	err := v.machines.Reset(ctx, v.files.qmp(id))
	if err == nil {
		return nil
	}
	log.Printf("server %s: its VM could not be reset in place, so its power is cut and it is started again: %v", id, err)
	cut, cancel := context.WithTimeout(context.WithoutCancel(ctx), killTimeout)
	defer cancel()
	if err := v.machines.Kill(cut, unit(id)); err != nil {
		return err
	}
	return startAgain(ctx)
}

// Images reads base OS images and copies them onto drives; each call answers its context's error once that has ended.
type Images interface {
	// Inspect reads an image's format, named from its first bytes, and the size its guest sees, from the one file it opens
	// at path with openRegular and no other file.
	Inspect(ctx context.Context, path string) (Image, error)
	// CopyRaw writes an image onto a new sparse raw file, never reading a backing file the image names.
	CopyRaw(ctx context.Context, image Image, to string) error
}

// Image is a base OS image as qemu-img reads it.
type Image struct {
	Path   string
	Format string `json:"format"`
	Size   int64  `json:"virtual-size"`
	// Backing is the image's backing file, which the engine refuses.
	Backing string `json:"backing-filename"`
	// Specific holds a qcow2 image's external data file, which the engine refuses.
	Specific struct {
		Data struct {
			DataFile string `json:"data-file"`
		} `json:"data"`
	} `json:"format-specific"`
}

// Systemd runs VMs as transient units of the user's systemd session, with the workstation's QEMU.
type Systemd struct{}

// qemuPrograms are the paths distributions install QEMU at, the usual one first; the first one found runs.
var qemuPrograms = []string{"qemu-system-x86_64", "/usr/libexec/qemu-kvm"}

// qemuProgram is the path of the QEMU that runs the VMs.
func qemuProgram() (string, error) {
	for _, program := range qemuPrograms {
		if path, err := exec.LookPath(program); err == nil {
			return path, nil
		}
	}
	return "", fail(protocol.CodeUnsupported, "QEMU is not installed: neither %s is there (install the package qemu-system-x86, or qemu-kvm)", strings.Join(qemuPrograms, " on the PATH nor "))
}

func (Systemd) DriveTypes(ctx context.Context) ([]protocol.DriveType, error) {
	qemu, err := qemuProgram()
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, qemu, "-device", "help").Output()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return nil, fail(protocol.CodeInternal, "%s -device help: %v: %s", qemu, err, strings.TrimSpace(string(exit.Stderr)))
	case err != nil:
		return nil, fail(protocol.CodeInternal, "%s -device help: %v", qemu, err)
	}
	has := func(device string) bool { return bytes.Contains(out, []byte(`name "`+device+`",`)) }
	var types []protocol.DriveType
	if has("nvme") {
		types = append(types, protocol.DriveNVMe)
	}
	if has("ide-hd") && has("ich9-ahci") {
		types = append(types, protocol.DriveSSD, protocol.DriveHDD)
	}
	return types, nil
}

func (Systemd) Start(ctx context.Context, unit string, in Entry, args []string) error {
	qemu, err := qemuProgram()
	if err != nil {
		return err
	}
	kvm, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return fail(protocol.CodeUnsupported, "QEMU cannot use KVM: %v", err)
	}
	_ = kvm.Close()
	// The namespace gives a process every capability there, and QEMU needs none.
	command := append(in.command("setpriv", "--bounding-set=-all", "--inh-caps=-all", "--", qemu), args...)
	return runUnit(ctx, unit, in.bound(), command)
}

// unitStopLimit bounds systemd's stop of a unit, which cuts its power with SIGKILL.
const unitStopLimit = 5 * time.Second

// runUnit runs a command as a transient user unit with properties beside its own. Stopping the unit
// kills it at once: the guest is shut down through QMP, so a stop is always a power cut. The unit cannot set up
// io_uring, so QEMU runs its event loop on epoll: on io_uring, QEMU 11.1 can miss a wakeup and stall a boot.
func runUnit(ctx context.Context, unit string, properties, command []string) error {
	return transient(ctx, unit, "A server of the autark8s dev platform", append([]string{
		"--property=Type=exec", "--property=NoNewPrivileges=yes",
		"--property=SystemCallFilter=~io_uring_setup", "--property=SystemCallErrorNumber=ENOSYS",
		"--property=KillSignal=SIGKILL", fmt.Sprintf("--property=TimeoutStopSec=%dms", unitStopLimit.Milliseconds())}, properties...), command)
}

// awaitLimit bounds the wait for a started QEMU to answer.
var awaitLimit = 30 * time.Second

// awaitPoll is how often a started QEMU is asked.
const awaitPoll = 20 * time.Millisecond

func (s Systemd) Await(ctx context.Context, unit, qmp string) error {
	waiting, cancel := context.WithTimeout(ctx, awaitLimit)
	defer cancel()
	for {
		// QEMU's main loop answers a command, and runs only once every drive and device is set up.
		if qmpCommand(waiting, qmp, "query-status") == nil {
			return nil
		}
		states, err := s.States(waiting, []string{unit})
		if err == nil && (states[unit] == protocol.VMFailed || states[unit] == protocol.VMStopped) {
			return fail(protocol.CodeInternal, "QEMU ended as %s started: %s(journalctl --user -u %s says more)", unit, lastWords(ctx, unit), unit)
		}
		select {
		case <-waiting.Done():
			return s.giveUp(ctx, unit)
		case <-time.After(awaitPoll):
		}
	}
}

// giveUp kills a unit whose QEMU did not answer, so that the next start is a new one, and says why the wait ended.
func (s Systemd) giveUp(ctx context.Context, unit string) error {
	cut, cancel := context.WithTimeout(context.WithoutCancel(ctx), killTimeout)
	defer cancel()
	left := "its power was cut"
	if err := s.Kill(cut, unit); err != nil {
		left = fmt.Sprintf("its power could not be cut: %v", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("the request ended while the engine waited for QEMU to answer in %s, and %s: %w", unit, left, err)
	}
	return fail(protocol.CodeInternal, "QEMU did not answer within %s in %s, and %s (journalctl --user -u %s says more)", awaitLimit, unit, left, unit)
}

// journalLimit bounds the wait for the journal to hold what a unit that just ended wrote.
const journalLimit = time.Second

// lastWords is the end of what a failed unit's own processes wrote in its last run, with a space after it, or nothing
// when the journal does not give it. It finds the run by its main process: the journal can lack the unit and the
// invocation of a line whose process ended before the line was read.
func lastWords(ctx context.Context, unit string) string {
	ctx, cancel := context.WithTimeout(ctx, journalLimit)
	defer cancel()
	pid, err := lastRun(ctx, unit, "ExecMainPID")
	if err != nil || pid == "" || pid == "0" {
		return ""
	}
	since, err := lastRun(ctx, unit, "ExecMainStartTimestamp")
	if err != nil || since == "" {
		return ""
	}
	for ctx.Err() == nil {
		out, _ := exec.CommandContext(ctx, "journalctl", "--user", "--quiet", "--no-pager", "--output=cat", "--lines=5", "--since="+since, "_PID="+pid).Output()
		if words := strings.TrimSpace(string(out)); words != "" {
			return words + " "
		}
		select {
		case <-ctx.Done():
		case <-time.After(awaitPoll):
		}
	}
	return ""
}

// lastRun reads one property of a unit's last run, a time as seconds since the epoch.
func lastRun(ctx context.Context, unit, property string) (string, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "--user", "show", "--timestamp=unix", "--property="+property, "--value", "--", unit).Output()
	return strings.TrimSpace(string(out)), err
}

func (Systemd) States(ctx context.Context, units []string) (map[string]protocol.VMState, error) {
	states := make(map[string]protocol.VMState, len(units))
	if len(units) == 0 {
		return states, nil
	}
	args := append([]string{"--user", "show", "--property=Id,LoadState,ActiveState", "--"}, units...)
	out, err := exec.CommandContext(ctx, "systemctl", args...).Output()
	if err != nil {
		return nil, fail(protocol.CodeInternal, "systemctl --user show: %v", err)
	}
	for _, block := range strings.Split(strings.TrimSpace(string(out)), "\n\n") {
		fields := map[string]string{}
		scanner := bufio.NewScanner(strings.NewReader(block))
		for scanner.Scan() {
			if key, value, ok := strings.Cut(scanner.Text(), "="); ok {
				fields[key] = value
			}
		}
		states[fields["Id"]] = vmState(fields["LoadState"], fields["ActiveState"])
	}
	return states, nil
}

// vmState maps systemd's load and active states onto a VM's.
func vmState(load, active string) protocol.VMState {
	switch {
	case load != "loaded":
		return protocol.VMStopped
	case active == "active" || active == "reloading":
		return protocol.VMRunning
	case active == "activating":
		return protocol.VMStarting
	case active == "deactivating":
		return protocol.VMStopping
	case active == "failed":
		return protocol.VMFailed
	default:
		return protocol.VMStopped
	}
}

// qmpTimeout bounds one QMP exchange: QEMU answers one client at a time, and a hung QEMU answers none.
var qmpTimeout = 5 * time.Second

func (Systemd) Shutdown(ctx context.Context, qmp string) error {
	err := qmpCommand(ctx, qmp, "system_powerdown")
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return nil
	}
	return err
}

func (Systemd) Reset(ctx context.Context, qmp string) error {
	return qmpCommand(ctx, qmp, "system_reset")
}

// qmpCommand sends one command to a VM's QMP socket within qmpTimeout.
func qmpCommand(ctx context.Context, qmp, command string) error {
	ctx, cancel := context.WithTimeout(ctx, qmpTimeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", qmp)
	if err != nil {
		return fmt.Errorf("the VM's QMP socket %s: %w", qmp, err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	reader := bufio.NewReader(conn)
	if _, err := reader.ReadBytes('\n'); err != nil {
		return fail(protocol.CodeInternal, "the VM's QMP socket %s sent no greeting: %v", qmp, err)
	}
	for _, command := range []string{"qmp_capabilities", command} {
		if err := qmpExecute(conn, reader, command); err != nil {
			return fail(protocol.CodeInternal, "the VM's QMP socket %s: %s: %v", qmp, command, err)
		}
	}
	return nil
}

// qmpExecute sends one QMP command and reads up to its answer, past any event.
func qmpExecute(conn net.Conn, reader *bufio.Reader, command string) error {
	if _, err := fmt.Fprintf(conn, `{"execute": %q}`+"\n", command); err != nil {
		return err
	}
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return err
		}
		var answer struct {
			Return json.RawMessage `json:"return"`
			Error  *struct {
				Desc string `json:"desc"`
			} `json:"error"`
		}
		if err := json.Unmarshal(line, &answer); err != nil {
			return err
		}
		switch {
		case answer.Error != nil:
			return errors.New(answer.Error.Desc)
		case answer.Return != nil:
			return nil
		}
	}
}

func (s Systemd) Kill(ctx context.Context, unit string) error {
	err := systemctl(ctx, "stop", unit)
	_ = systemctl(ctx, "reset-failed", unit)
	if err == nil {
		return nil
	}
	states, statesErr := s.States(ctx, []string{unit})
	if statesErr == nil && states[unit] == protocol.VMStopped {
		return nil
	}
	return fail(protocol.CodeInternal, "systemctl --user stop %s: %v", unit, err)
}

func systemctl(ctx context.Context, verb, unit string) error {
	out, err := exec.CommandContext(ctx, "systemctl", "--user", verb, "--", unit).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// QemuImg reads and copies images with qemu-img.
type QemuImg struct{}

// Inspect reads the file it opened and found regular, through a descriptor qemu-img inherits, so a file put in the
// path's place meanwhile, such as a FIFO that never answers, is never read. It gives qemu-img the format, raw for any
// but qcow2, so that qemu-img never probes one and opens the files a format such as a VMDK descriptor names.
func (QemuImg) Inspect(ctx context.Context, path string) (Image, error) {
	file, err := openRegular(path)
	if err != nil {
		return Image{}, err
	}
	defer file.Close()
	head := make([]byte, probeBytes)
	n, err := file.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return Image{}, err
	}
	format, given := imageFormat(head[:n]), "raw"
	if format == "qcow2" {
		given = format
	}
	command := exec.CommandContext(ctx, "qemu-img", "info", "-f", given, "--output=json", "/dev/fd/3")
	command.ExtraFiles = []*os.File{file}
	out, err := command.Output()
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return Image{}, fail(protocol.CodeUnsupported, "qemu-img is not installed (install the package qemu-img)")
	case err != nil && ctx.Err() != nil:
		return Image{}, ctx.Err()
	case errors.As(err, &exit):
		return Image{}, fail(protocol.CodeInvalid, "qemu-img cannot read the image %s: %s", path, strings.TrimSpace(string(exit.Stderr)))
	case err != nil:
		return Image{}, err
	}
	image := Image{Path: path}
	if err := json.Unmarshal(out, &image); err != nil {
		return Image{}, fmt.Errorf("qemu-img info %s: %w", path, err)
	}
	image.Format = format
	if format == "raw" {
		if err := checkRawImage(path, head[:n]); err != nil {
			return Image{}, err
		}
	}
	if format == "qcow2" && image.Backing == "" && image.Specific.Data.DataFile == "" {
		if err := checkQCOW2(ctx, file); err != nil {
			return Image{}, err
		}
	}
	return image, nil
}

// checkQCOW2 accepts intact images and those with leaked clusters alone.
func checkQCOW2(ctx context.Context, file *os.File) error {
	command := exec.CommandContext(ctx, "qemu-img", "check", "-q", "-f", "qcow2", "/dev/fd/3")
	command.ExtraFiles = []*os.File{file}
	out, err := command.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case !errors.As(err, &exit):
		return err
	case exit.ExitCode() == 3:
		return nil // Leaked clusters waste space but leave the data intact.
	case exit.ExitCode() == 2:
		return fail(protocol.CodeInvalid, "the image %s is damaged or was not closed cleanly: give a complete qcow2 image or repair a copy with qemu-img check -r all", file.Name())
	default:
		return fail(protocol.CodeInternal, "qemu-img could not check %s: %v: %s", file.Name(), err, strings.TrimSpace(string(out)))
	}
}

// CopyRaw never reads a qcow2 image's backing file, even one the image names.
func (QemuImg) CopyRaw(ctx context.Context, image Image, to string) error {
	source := map[string]any{"driver": image.Format, "file": map[string]string{"driver": "file", "filename": image.Path}}
	if image.Format == "qcow2" {
		source["backing"] = nil
	}
	options, err := json.Marshal(source)
	if err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, "qemu-img", "convert", "-q", "-O", "raw", "json:"+string(options), to).CombinedOutput()
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fail(protocol.CodeInternal, "qemu-img could not copy %s onto %s: %v: %s", image.Path, to, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Firmware is UEFI firmware's code and the template of its variables, as a distribution packages them.
type Firmware struct {
	Code string
	Vars string
}

// DefaultFirmware is OVMF as Fedora and AlmaLinux, and as Debian and Ubuntu, package it.
var DefaultFirmware = []Firmware{
	{Code: "/usr/share/edk2/ovmf/OVMF_CODE.fd", Vars: "/usr/share/edk2/ovmf/OVMF_VARS.fd"},
	{Code: "/usr/share/OVMF/OVMF_CODE_4M.fd", Vars: "/usr/share/OVMF/OVMF_VARS_4M.fd"},
}

const noFirmware = "no UEFI firmware for QEMU: install OVMF (the package edk2-ovmf, or ovmf)"

// firmwareFor finds the installed firmware whose variables' template has a size, as a server's variables have.
func firmwareFor(candidates []Firmware, size int64) (Firmware, error) {
	for _, f := range candidates {
		vars, err := os.Stat(f.Vars)
		if err != nil || (size >= 0 && vars.Size() != size) {
			continue
		}
		if _, err := os.Stat(f.Code); err == nil {
			return f, nil
		}
	}
	if size < 0 {
		return Firmware{}, fail(protocol.CodeUnsupported, noFirmware)
	}
	return Firmware{}, fail(protocol.CodeUnsupported, "%s whose variables are %d bytes, as this server's are", noFirmware, size)
}

// vm is what a server's QEMU command line is made from.
type vm struct {
	ID        string
	Hardware  protocol.Hardware
	Firmware  Firmware
	Vars      string
	DrivePath func(i int) string
	Seed      string
	Tap       string
	Console   string
	QMP       string
}

// sataPorts is how many drives each AHCI controller takes; q35 has one built in, on the bus "ide".
const sataPorts = 6

// args is QEMU's command line for a VM. No drive has a boot index: the firmware falls back to the first drive that
// boots, and keeps the boot order an install leaves in its variables.
func (v vm) args() []string {
	h := v.Hardware
	cpu := "host"
	if h.CPUShown != "" {
		cpu += ",model-id=" + option(h.CPUShown)
	}
	args := []string{
		"-name", option(v.ID), "-machine", "q35,accel=kvm", "-cpu", cpu,
		"-smp", fmt.Sprintf("%d,sockets=1,cores=%d,threads=%d", h.Cores*h.ThreadsPerCore, h.Cores, h.ThreadsPerCore),
		"-m", fmt.Sprintf("%dM", h.MemoryMiB),
		"-display", "none", "-nodefaults", "-no-user-config",
		"-drive", "if=pflash,format=raw,unit=0,readonly=on,file=" + option(v.Firmware.Code),
		"-drive", "if=pflash,format=raw,unit=1,file=" + option(v.Vars),
	}
	port := 0
	sata := func() string {
		controller, n := port/sataPorts, port%sataPorts
		port++
		if controller == 0 {
			return fmt.Sprintf("ide.%d", n)
		}
		if n == 0 {
			args = append(args, "-device", fmt.Sprintf("ahci,id=sata%d", controller))
		}
		return fmt.Sprintf("sata%d.%d", controller, n)
	}
	for i, d := range h.Drives {
		id := fmt.Sprintf("drive%d", i)
		args = append(args, "-drive", fmt.Sprintf("file=%s,if=none,id=%s,format=raw,discard=unmap", option(v.DrivePath(i)), id))
		device := "nvme,drive=" + id
		if d.Type != protocol.DriveNVMe {
			rotation := 7200
			if d.Type == protocol.DriveSSD {
				rotation = 1
			}
			device = fmt.Sprintf("ide-hd,drive=%s,bus=%s,rotation_rate=%d", id, sata(), rotation)
		}
		device += ",serial=" + option(d.Serial)
		if d.Model != "" {
			device += ",model=" + option(d.Model)
		}
		args = append(args, "-device", device)
	}
	return append(args,
		"-drive", "file="+option(v.Seed)+",if=none,id=seed,format=raw,readonly=on,media=cdrom",
		"-device", "ide-cd,drive=seed,bus="+sata(),
		"-netdev", "tap,id=uplink,ifname="+option(v.Tap)+",script=no,downscript=no",
		"-device", "virtio-net-pci,netdev=uplink,mac="+h.MAC,
		"-chardev", "file,id=console,path="+option(v.Console)+",append=on", "-serial", "chardev:console",
		"-qmp", "unix:"+option(v.QMP)+",server=on,wait=off",
	)
}

// option escapes a value inside one of QEMU's comma-separated options.
func option(value string) string {
	return strings.ReplaceAll(value, ",", ",,")
}

// memTotalMiB reads the workstation's memory from /proc/meminfo.
func memTotalMiB() (int, error) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	for line := range bytes.Lines(raw) {
		var kib int
		if _, err := fmt.Sscanf(string(line), "MemTotal: %d kB", &kib); err == nil {
			return kib / 1024, nil
		}
	}
	return 0, errors.New("/proc/meminfo has no MemTotal")
}
