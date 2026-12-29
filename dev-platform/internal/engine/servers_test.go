// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGtest test@example"

// image writes a raw base OS image of some bytes, and returns its path.
func (w *world) image(name string, size int) string {
	w.t.Helper()
	path := filepath.Join(w.dir, name)
	if err := os.WriteFile(path, bytes.Repeat([]byte{0x5a}, size), 0o600); err != nil {
		w.t.Fatal(err)
	}
	return path
}

// described is a description of a CPU, memory in GiB and drives, each as its type and capacity.
func described(cpu string, memory int, drives ...protocol.Drive) []byte {
	var list []string
	for _, d := range drives {
		list = append(list, fmt.Sprintf(`{"type": %q, "capacity_gib": %d}`, d.Type, d.CapacityGiB))
	}
	return fmt.Appendf(nil, `{"cpu": %q, "memory_gib": %d, "drives": [%s]}`, cpu, memory, strings.Join(list, ", "))
}

// spec is a server's request in a namespace, with an NVMe drive for the image and an SSD and an HDD beside it.
func (w *world) spec(namespace, name, address string) protocol.ServerSpec {
	return protocol.ServerSpec{
		ServerOrder: protocol.ServerOrder{
			Namespace: namespace,
			Name:      name,
			Image:     w.image("base.img", 4096),
			Address:   netip.MustParseAddr(address),
			SSHKeys:   []string{testKey},
		},
		Description: described("Intel Core i7-6700", 4,
			protocol.Drive{Type: protocol.DriveNVMe, CapacityGiB: 20},
			protocol.Drive{Type: protocol.DriveSSD, CapacityGiB: 100},
			protocol.Drive{Type: protocol.DriveHDD, CapacityGiB: 4000}),
	}
}

func (w *world) mustServer(spec protocol.ServerSpec) protocol.Server {
	w.t.Helper()
	s, err := w.client.CreateServer(context.Background(), spec)
	if err != nil {
		w.t.Fatalf("create server %s: %v", spec.Name, err)
	}
	return s
}

func (w *world) listServers(namespace string) []protocol.Server {
	w.t.Helper()
	servers, err := w.client.Servers(context.Background(), namespace)
	if err != nil {
		w.t.Fatalf("list servers: %v", err)
	}
	return servers
}

// files lists what a server's folder holds.
func (w *world) files(id string) []string {
	entries, _ := os.ReadDir(filepath.Join(w.serverHost.Dir, id))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// firstBytes reads the start of a file, which may be a large sparse drive.
func firstBytes(t *testing.T, path string, n int) []byte {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	head := make([]byte, n)
	if _, err := file.ReadAt(head, 0); err != nil {
		t.Fatal(err)
	}
	return head
}

func size(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func TestADriveQEMUCannotMakeIsRefusedAtCreateAndAtStart(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	s := w.mustServer(spec)
	if _, err := w.client.StopServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	w.machines.driveTypes = []protocol.DriveType{protocol.DriveSSD, protocol.DriveHDD}
	refusedSaying := func(err error, words ...string) {
		t.Helper()
		var refused *protocol.Error
		if !errors.As(err, &refused) || refused.Code != protocol.CodeUnsupported {
			t.Fatalf("not refused as unsupported: %v", err)
		}
		for _, w := range words {
			if !strings.Contains(refused.Message, w) {
				t.Fatalf("the refusal does not say %q: %s", w, refused.Message)
			}
		}
	}

	_, err := w.client.CreateServer(context.Background(), w.spec("dev", "db", "198.51.100.11"))
	refusedSaying(err, "drive 0 is of the type nvme", "it makes ssd, hdd): order one of those")
	if servers := w.listServers(""); len(servers) != 1 {
		t.Fatalf("the refused server is recorded: %+v", servers)
	}
	starts, uplinks := w.machines.starts, w.insides.uplinkCount()
	_, err = w.client.StartServer(context.Background(), s.ID)
	refusedSaying(err, "server "+s.ID+" cannot start", "drive 0 is of the type nvme")
	if listed := w.listServers(""); w.machines.starts != starts || w.insides.uplinkCount() != uplinks || listed[0].VM != protocol.VMStopped {
		t.Fatalf("a refused start started something: %d starts, %d uplinks, %+v", w.machines.starts-starts, w.insides.uplinkCount()-uplinks, listed[0])
	}

	spec = w.spec("dev", "db", "198.51.100.11")
	spec.Description = described("Intel Core i7-6700", 4, protocol.Drive{Type: protocol.DriveSSD, CapacityGiB: 20}, protocol.Drive{Type: protocol.DriveHDD, CapacityGiB: 20})
	if s := w.mustServer(spec); s.VM != protocol.VMRunning {
		t.Fatalf("a server with drives QEMU makes: %+v", s)
	}
}

func TestServerCreateListStopStartRemove(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "web-1", "198.51.100.10"))
	if s.State != protocol.ServerCreated || s.VM != protocol.VMRunning || !strings.HasPrefix(s.ID, "srv-") ||
		s.Unit != "autark8s-dev-"+s.ID+".service" || s.Gateway != netip.MustParsePrefix("198.51.100.1/24") || s.Resolver != netip.MustParseAddr("198.51.100.1") {
		t.Fatalf("created: %+v", s)
	}
	if image, _ := os.ReadFile(s.Image); !bytes.Equal(image, bytes.Repeat([]byte{0x5a}, 4096)) {
		t.Fatal("the image was changed")
	}
	dir := filepath.Join(w.serverHost.Dir, s.ID)
	if files := w.files(s.ID); !slices.Equal(files, []string{"console.log", "drive0.raw", "drive1.raw", "drive2.raw", "efivars.fd", "seed.iso"}) {
		t.Fatalf("the server's folder holds %v", files)
	}
	if head := firstBytes(t, filepath.Join(dir, "drive0.raw"), 8192); size(t, filepath.Join(dir, "drive0.raw")) != 20<<30 ||
		!bytes.Equal(head[:4096], bytes.Repeat([]byte{0x5a}, 4096)) || head[4096] != 0 {
		t.Fatal("drive0 does not have its capacity, or does not start with the image")
	}
	if size(t, filepath.Join(dir, "drive2.raw")) != 4000<<30 {
		t.Fatal("drive2 does not have its capacity")
	}
	if vars, _ := os.ReadFile(filepath.Join(dir, "efivars.fd")); !bytes.Equal(vars, bytes.Repeat([]byte{0xa5}, 1024)) {
		t.Fatal("the firmware variables are not the firmware's template")
	}
	_, meta, _, _, network := readSeed(t, filepath.Join(dir, "seed.iso"))
	uplink := network["ethernets"].(map[string]any)["uplink"].(map[string]any)
	if meta["local-hostname"] != "web-1" || meta["instance-id"] != s.ID || uplink["match"].(map[string]any)["macaddress"] != s.MAC ||
		uplink["addresses"].([]any)[0] != "198.51.100.10/24" {
		t.Fatalf("the seed: %v, %v", meta, uplink)
	}
	vm, _ := w.machines.vm(unit(s.ID))
	tap := "tap,id=uplink,ifname=br0-h0,script=no,downscript=no"
	for _, want := range []string{tap, "virtio-net-pci,netdev=uplink,mac=" + s.MAC, "4096M",
		"host,model-id=Intel(R) Core(TM) i7-6700 CPU @ 3.40GHz", "8,sockets=1,cores=4,threads=2",
		"file=" + filepath.Join(dir, "seed.iso") + ",if=none,id=seed,format=raw,readonly=on,media=cdrom",
		"file," + "id=console,path=" + filepath.Join(dir, "console.log") + ",append=on"} {
		if !slices.Contains(vm.args, want) {
			t.Fatalf("QEMU's arguments lack %q: %q", want, vm.args)
		}
	}
	if vm.in.Unit != holderUnit("dev") || s.Uplink != "br0-h0" {
		t.Fatalf("the VM is in %+v, on the uplink %s", vm.in, s.Uplink)
	}
	if w.insides.uplinkCount() != 1 {
		t.Fatalf("%d uplinks", w.insides.uplinkCount())
	}

	listed := w.listServers("")
	if len(listed) != 1 || listed[0].ID != s.ID || listed[0].Name != "web-1" || listed[0].Namespace != "dev" || listed[0].VM != protocol.VMRunning ||
		listed[0].CPU != "Intel Core i7-6700" || listed[0].Drives[1].Serial != strings.ToUpper(s.ID)+"-1" {
		t.Fatalf("listed: %+v", listed)
	}

	for range 2 {
		stopped, err := w.client.StopServer(context.Background(), s.ID)
		if err != nil || stopped.VM != protocol.VMStopped {
			t.Fatalf("stopped: %+v, %v", stopped, err)
		}
	}
	if w.machines.shutdowns != 1 || w.machines.kills != 0 {
		t.Fatalf("a guest that shut down when asked: %d shutdowns, %d kills", w.machines.shutdowns, w.machines.kills)
	}
	for range 2 {
		started, err := w.client.StartServer(context.Background(), s.ID)
		if err != nil || started.VM != protocol.VMRunning {
			t.Fatalf("started: %+v, %v", started, err)
		}
	}
	if again, _ := w.machines.vm(unit(s.ID)); w.machines.starts != 2 || !slices.Equal(again.args, vm.args) {
		t.Fatalf("started %d times; the second time with %q", w.machines.starts, again.args)
	}

	for range 2 {
		if err := w.client.RemoveServer(context.Background(), s.ID); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}
	if _, running := w.machines.vm(unit(s.ID)); running || w.insides.uplinkCount() != 0 || len(w.listServers("")) != 0 {
		t.Fatalf("left after remove: unit %v, %d uplinks, %+v", running, w.insides.uplinkCount(), w.listServers(""))
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the server's folder is left: %v", err)
	}
	if _, err := w.client.Server(context.Background(), s.ID); code(err) != protocol.CodeNotFound {
		t.Fatalf("reading a removed server: %v", err)
	}
}

func TestStopCutsThePowerAfterTheLimit(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	w.machines.ignoreShutdown = true
	began := time.Now()
	stopped, err := w.client.StopServer(context.Background(), s.ID)
	if err != nil || stopped.VM != protocol.VMStopped || w.machines.kills != 1 || time.Since(began) < w.serverHost.StopLimit {
		t.Fatalf("stopped %+v, %v, %d kills, after %s", stopped, err, w.machines.kills, time.Since(began))
	}
}

func TestAStopThatWaitedForTheEngineGivesTheGuestItsFullTime(t *testing.T) {
	w := newWorld(t)
	w.serverHost.StopLimit = time.Second
	limits := DefaultLimits
	defer func() { DefaultLimits = limits }()
	DefaultLimits.Work = 600 * time.Millisecond
	w.restart()
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	w.machines.ignoreShutdown = true
	const waited, shutsDownIn = 400 * time.Millisecond, 400 * time.Millisecond
	w.engine.mu.Lock()
	time.AfterFunc(waited, w.engine.mu.Unlock)
	time.AfterFunc(waited+shutsDownIn, func() {
		w.machines.mu.Lock()
		defer w.machines.mu.Unlock()
		delete(w.machines.vms, unit(s.ID))
	})
	if stopped, err := w.client.StopServer(ctxTests, s.ID); err != nil || stopped.VM != protocol.VMStopped {
		t.Errorf("stopped %+v, %v", stopped, err)
	}
	if w.machines.kills != 0 {
		t.Error("the power of a guest that was shutting down was cut")
	}
}

func TestAFailedServerIsListedSoAndStartsAgain(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	w.machines.set(unit(s.ID), protocol.VMFailed)
	if listed := w.listServers("dev"); listed[0].VM != protocol.VMFailed {
		t.Fatalf("listed: %+v", listed[0])
	}
	started, err := w.client.StartServer(context.Background(), s.ID)
	if err != nil || started.VM != protocol.VMRunning {
		t.Fatalf("started: %+v, %v", started, err)
	}
}

func TestAServerWhoseQEMUEndsAtOnceIsNotAnsweredAsRunning(t *testing.T) {
	const cause = "Could not open 'drive0.raw': Permission denied"
	ctx := context.Background()
	for name, act := range map[string]func(w *world, id string) (protocol.Server, error){
		"create": func(w *world, _ string) (protocol.Server, error) {
			return w.client.CreateServer(ctx, w.spec("dev", "new", "198.51.100.11"))
		},
		"start": func(w *world, id string) (protocol.Server, error) {
			if _, err := w.client.StopServer(ctx, id); err != nil {
				t.Fatal(err)
			}
			return w.client.StartServer(ctx, id)
		},
		"reset that starts it again": func(w *world, id string) (protocol.Server, error) {
			w.machines.resetFailure = errors.New("the VM's QMP socket sent no greeting")
			return w.client.ResetServer(ctx, id)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			s := w.mustServer(w.spec("dev", "", "198.51.100.10"))
			w.machines.endsAtOnce = cause
			answered, err := act(w, s.ID)
			if err == nil || !strings.Contains(err.Error(), cause) {
				t.Fatalf("answered %q, %v", answered.VM, err)
			}
		})
	}
}

func TestServersOfTwoNamespacesSideBySide(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	w.mustCreate("b", "203.0.113.1/24")
	sa := w.mustServer(w.spec("a", "web", "198.51.100.10"))
	sb := w.mustServer(w.spec("b", "web", "203.0.113.10"))
	if listed := w.listServers("a"); len(listed) != 1 || listed[0].ID != sa.ID {
		t.Fatalf("a's servers: %+v", listed)
	}
	if _, err := w.client.Servers(context.Background(), "c"); code(err) != protocol.CodeNotFound {
		t.Fatalf("the servers of no namespace: %v", err)
	}
	if err := w.client.RemoveNamespace(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if _, running := w.machines.vm(unit(sa.ID)); running || w.files(sa.ID) != nil {
		t.Fatalf("a's server is left: running %v, files %v", running, w.files(sa.ID))
	}
	listed := w.listServers("")
	if len(listed) != 1 || listed[0].ID != sb.ID || listed[0].VM != protocol.VMRunning || len(w.files(sb.ID)) != 6 || w.insides.uplinkCount() != 1 {
		t.Fatalf("b's server after removing a: %+v, files %v, %d uplinks", listed, w.files(sb.ID), w.insides.uplinkCount())
	}
	if held := w.insides.names(); !slices.Equal(held, []string{"b"}) {
		t.Fatalf("the networks left: %v", held)
	}
}

func TestAnAddressMustBeAFreeOneOfTheNamespace(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24", "203.0.113.1/28")
	first := w.mustServer(w.spec("dev", "a", "198.51.100.10"))
	for _, c := range []struct {
		address string
		code    protocol.ErrorCode
		says    string
	}{
		{"192.0.2.10", protocol.CodeRefused, "none of namespace dev's ranges"},
		{"198.51.100.1", protocol.CodeRefused, "gateway"},
		{"203.0.113.15", protocol.CodeRefused, "broadcast"},
		{"198.51.100.10", protocol.CodeConflict, "taken by server " + first.ID},
	} {
		_, err := w.client.CreateServer(context.Background(), w.spec("dev", "", c.address))
		if code(err) != c.code || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", c.address, err)
		}
	}
	second := w.mustServer(w.spec("dev", "", "203.0.113.2"))
	if second.Gateway != netip.MustParsePrefix("203.0.113.1/28") {
		t.Fatalf("a server in the second range has the gateway %s", second.Gateway)
	}
	if len(w.listServers("dev")) != 2 || w.machines.starts != 2 {
		t.Fatalf("refused servers were made: %+v", w.listServers("dev"))
	}
}

func TestARequestTheWorkstationCannotHoldIsRefused(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	backed := w.image("backed.qcow2", 512)
	big := filepath.Join(w.dir, "big.img")
	if err := os.Truncate(w.image("big.img", 0), 1<<30+1); err != nil {
		t.Fatal(err)
	}
	small := protocol.Drive{Type: protocol.DriveNVMe, CapacityGiB: 1}
	for name, change := range map[string]func(s *protocol.ServerSpec){
		"no namespace":         func(s *protocol.ServerSpec) { s.Namespace = "nope" },
		"more memory":          func(s *protocol.ServerSpec) { s.Description = described("Intel Core i7-6700", 16, small) },
		"no description":       func(s *protocol.ServerSpec) { s.Description = nil },
		"a small first drive":  func(s *protocol.ServerSpec) { s.Image = big; s.Description = described("Intel Core i7-6700", 4, small) },
		"a folder as image":    func(s *protocol.ServerSpec) { s.Image = w.dir },
		"a relative image":     func(s *protocol.ServerSpec) { s.Image = "base.img" },
		"no key":               func(s *protocol.ServerSpec) { s.SSHKeys = nil },
		"a private key":        func(s *protocol.ServerSpec) { s.SSHKeys = []string{"-----BEGIN OPENSSH PRIVATE KEY-----"} },
		"two keys in one":      func(s *protocol.ServerSpec) { s.SSHKeys = []string{testKey + "\n" + testKey} },
		"a name with capitals": func(s *protocol.ServerSpec) { s.Name = "Web" },
		"an IPv6 resolver":     func(s *protocol.ServerSpec) { s.Resolver = netip.MustParseAddr("2001:db8::1") },
		"a backing file": func(s *protocol.ServerSpec) {
			s.Image = backed
			w.images.backing = "/home/someone/base.qcow2"
		},
		"a data file": func(s *protocol.ServerSpec) {
			s.Image = backed
			w.images.dataFile = "/home/someone/data.raw"
		},
	} {
		spec := w.spec("dev", "", "198.51.100.10")
		change(&spec)
		_, err := w.client.CreateServer(context.Background(), spec)
		w.images.backing, w.images.dataFile = "", ""
		if err == nil || source(err) != protocol.SourceEngine {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(w.listServers("")) != 0 || w.machines.starts != 0 {
		t.Fatalf("a refused request made a server: %+v", w.listServers(""))
	}
}

func TestAnImageSwappedAfterItsLastCheckIsNotCopied(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	w.images.inspected = func(reads int) {
		if reads != 2 {
			return
		}
		swapped := filepath.Join(w.dir, "swapped.img")
		if err := os.WriteFile(swapped, bytes.Repeat([]byte{0xee}, 4096), 0o600); err != nil {
			t.Error(err)
		}
		if err := os.Rename(swapped, spec.Image); err != nil {
			t.Error(err)
		}
	}
	s := w.mustServer(spec)
	if head := firstBytes(t, filepath.Join(w.serverHost.Dir, s.ID, "drive0.raw"), 4096); !bytes.Equal(head, bytes.Repeat([]byte{0x5a}, 4096)) {
		t.Fatal("the first drive holds the file put in the image's place after its check")
	}
	if files := w.files(s.ID); slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, "image") }) {
		t.Fatalf("the engine's copy of the image is left in the server's folder: %v", files)
	}
}

func TestTheImageCheckedIsTheEnginesCopyAndNotTheFileAtThePath(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	spec.Description = described("Intel Core i7-6700", 4, protocol.Drive{Type: protocol.DriveNVMe, CapacityGiB: 1})
	small := w.image("small.img", 4096)
	big := w.image("big.img", 0)
	if err := os.Truncate(big, 1<<30+1); err != nil {
		t.Fatal(err)
	}
	put := func(from string) {
		if err := copyFile(from, spec.Image+".next"); err != nil {
			t.Error(err)
		}
		if err := os.Rename(spec.Image+".next", spec.Image); err != nil {
			t.Error(err)
		}
	}
	firstRead := false
	w.images.inspected = func(reads int) {
		if reads == 1 {
			put(big)
			firstRead = true
		}
	}
	w.images.reading = func(path string) {
		if firstRead && path == spec.Image {
			put(small)
		}
	}
	_, err := w.client.CreateServer(context.Background(), spec)
	if code(err) != protocol.CodeInvalid || !strings.Contains(fmt.Sprint(err), "the image "+spec.Image+" needs a first drive of 2 GiB") {
		t.Fatalf("a create whose image grew past its drive after its first read: %v", err)
	}
	if strings.Contains(fmt.Sprint(err), w.serverHost.Dir) {
		t.Fatalf("the refusal names the engine's copy of the image: %v", err)
	}
	for _, s := range w.listServers("dev") {
		if slices.Contains(w.files(s.ID), "drive0.raw") {
			t.Fatalf("the first drive was written from an image too large for it: %v", w.files(s.ID))
		}
	}
}

func TestNoRefusalNamesTheEnginesCopyOfTheImage(t *testing.T) {
	for name, failure := range map[string]func(path string) error{
		"an engine error": func(path string) error {
			return fail(protocol.CodeInvalid, "qemu-img cannot read the image %s: bad", path)
		},
		"another error": func(path string) error { return fmt.Errorf("qemu-img info %s: %w", path, io.ErrUnexpectedEOF) },
		"a joined error": func(path string) error {
			return errors.Join(fail(protocol.CodeInvalid, "qemu-img cannot read the image %s: bad", path), fmt.Errorf("close %s: bad", path))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			spec := w.spec("dev", "web", "198.51.100.10")
			w.images.failRead = func(path string) error {
				if strings.HasPrefix(path, w.serverHost.Dir) {
					return failure(path)
				}
				return nil
			}
			_, err := w.client.CreateServer(context.Background(), spec)
			if err == nil || strings.Contains(err.Error(), w.serverHost.Dir) || !strings.Contains(err.Error(), spec.Image) ||
				(name != "another error") != (code(err) == protocol.CodeInvalid) {
				t.Fatalf("a create whose copy of the image cannot be read: %v", err)
			}
		})
	}
}

func TestACreateCutWhileItsImageIsCopiedNamesTheImage(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	w.images.stall = true
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := w.engine.CreateServer(ctx, spec)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(fmt.Sprint(err), "the request ended while the image "+spec.Image+" was read") {
		t.Fatalf("a create cut while its image is copied: %v", err)
	}
}

func TestACreateWhoseServerIsMadeWhileItReadsItsImageAnswersThatServer(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	var meanwhile protocol.Server
	w.images.reading = func(string) {
		w.images.reading = nil
		var err error
		if meanwhile, err = w.engine.CreateServer(context.Background(), spec); err != nil {
			t.Error(err)
		}
	}
	s, err := w.engine.CreateServer(context.Background(), spec)
	if err != nil || s.ID != meanwhile.ID || len(w.listServers("dev")) != 1 {
		t.Fatalf("a create whose server was made while it read its image: %+v, %v, beside %+v; listed %+v", s, err, meanwhile, w.listServers("dev"))
	}
}

func TestAPanicWhileTheLockIsReleasedLeavesTheEngineAnsweringTheNextRequest(t *testing.T) {
	for name, during := range map[string]func(w *world, spec protocol.ServerSpec, path string) bool{
		"the first read": func(_ *world, spec protocol.ServerSpec, path string) bool { return path == spec.Image },
		"the copy": func(w *world, _ protocol.ServerSpec, path string) bool {
			return strings.HasPrefix(path, w.serverHost.Dir)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			spec := w.spec("dev", "web", "198.51.100.10")
			w.images.reading = func(path string) {
				if during(w, spec, path) {
					w.images.reading = nil
					panic("the image could not be read")
				}
			}
			if _, err := w.client.CreateServer(context.Background(), spec); err == nil {
				t.Fatal("the create whose read panicked answered success")
			}
			if s := w.mustServer(spec); s.State != protocol.ServerCreated {
				t.Fatalf("the create after the panic: %+v", s)
			}
		})
	}
}

func TestARepeatedCreateAnswersTheServer(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	first := w.mustServer(spec)
	again := w.mustServer(spec)
	if again.ID != first.ID || again.MAC != first.MAC || len(w.listServers("dev")) != 1 || w.machines.starts != 1 {
		t.Fatalf("the repeat made %+v beside %+v", again, first)
	}
	drive := protocol.Drive{Type: protocol.DriveNVMe, CapacityGiB: 20}
	for name, description := range map[string][]byte{
		"memory": described("Intel Core i7-6700", 8, first.Drives...),
		"CPU":    described("Intel Core i7-8700", 4, first.Drives...),
		"drives": described("Intel Core i7-6700", 4, drive, drive, drive),
	} {
		spec.Description = description
		if _, err := w.client.CreateServer(context.Background(), spec); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), first.ID) ||
			!strings.Contains(err.Error(), "choose another name and leave the address out, or remove it first to make it again") {
			t.Fatalf("a create with another %s under the same name: %v", name, err)
		}
	}
	unnamed := w.spec("dev", "", "198.51.100.11")
	if a, b := w.mustServer(unnamed), w.mustServer(w.spec("dev", "", "198.51.100.12")); a.ID == b.ID || a.MAC == b.MAC {
		t.Fatalf("two servers share an ID or a MAC: %+v, %+v", a, b)
	}
}

func TestARepeatedCreateAnswersAtOnceWithoutReadingItsImage(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	first := w.mustServer(spec)
	reads := 0
	w.images.reading = func(string) { reads++ }
	for _, spoil := range []struct {
		name string
		do   func() error
	}{
		{"too large", func() error { return os.Truncate(spec.Image, 21<<30) }},
		{"hung", func() error { w.images.hang = spec.Image; return nil }},
		{"missing", func() error { return os.Remove(spec.Image) }},
	} {
		name := spoil.name
		if err := spoil.do(); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		again, err := w.client.CreateServer(ctx, spec)
		cancel()
		if err != nil || again.ID != first.ID || reads != 0 {
			t.Fatalf("a repeat whose image is %s: %+v, %v, after %d reads of the image", name, again, err, reads)
		}
	}
	if len(w.listServers("dev")) != 1 {
		t.Fatalf("listed: %+v", w.listServers("dev"))
	}
}

func TestServersOfANamespaceHaveTheirOwnLocalMACs(t *testing.T) {
	draws := []string{"02:00:00:00:00:01", "02:00:00:00:00:01", "02:00:00:00:00:02"}
	defer func(was func() string) { drawMAC = was }(drawMAC)
	drawMAC = func() string {
		mac := draws[0]
		draws = draws[1:]
		return mac
	}
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	a, b := w.mustServer(w.spec("dev", "", "198.51.100.10")), w.mustServer(w.spec("dev", "", "198.51.100.11"))
	if a.MAC != "02:00:00:00:00:01" || b.MAC != "02:00:00:00:00:02" {
		t.Fatalf("made the MACs %s and %s", a.MAC, b.MAC)
	}
}

func TestAServerOfVersion010WorksOnAsItWas(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	id := w.mustServer(spec).ID
	if _, err := w.client.StopServer(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	w.stop()
	db, err := sql.Open("sqlite", filepath.Join(w.dir, "state", "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE servers RENAME COLUMN cores TO cpus;
		ALTER TABLE servers DROP COLUMN threads_per_core;
		ALTER TABLE servers DROP COLUMN cpu;
		ALTER TABLE servers DROP COLUMN cpu_shown;
		UPDATE servers SET memory_mib = 1536, cpus = 2, mac = '52:54:00:00:00:01';
		UPDATE drives SET model = 'EXAMPLE NVME', serial = 'S0001' WHERE position = 0;
		PRAGMA user_version = 12`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	w.start(w.netSock)

	s, err := w.client.StartServer(context.Background(), id)
	if err != nil || s.VM != protocol.VMRunning || s.CPU != "" || s.Cores != 2 || s.ThreadsPerCore != 1 || s.MemoryMiB != 1536 ||
		s.MAC != "52:54:00:00:00:01" || s.Drives[0].Model != "EXAMPLE NVME" || s.Drives[0].Serial != "S0001" {
		t.Fatalf("started: %+v, %v", s, err)
	}
	vm, _ := w.machines.vm(unit(id))
	for _, want := range []string{"host", "2,sockets=1,cores=2,threads=1", "1536M", "nvme,drive=drive0,serial=S0001,model=EXAMPLE NVME",
		"virtio-net-pci,netdev=uplink,mac=52:54:00:00:00:01"} {
		if !slices.Contains(vm.args, want) {
			t.Errorf("QEMU's arguments lack %q: %q", want, vm.args)
		}
	}
	if _, err := w.client.CreateServer(context.Background(), spec); code(err) != protocol.CodeConflict {
		t.Fatalf("a create of its name from a description: %v", err)
	}
	if err := w.client.RemoveServer(context.Background(), id); err != nil || len(w.listServers("")) != 0 {
		t.Fatalf("removed: %v, left %+v", err, w.listServers(""))
	}
}

func TestNextRequestFinishesACutOffCreate(t *testing.T) {
	for _, cut := range []string{"copy", "uplink"} {
		t.Run(cut, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			spec := w.spec("dev", "web", "198.51.100.10")
			w.images.stall = cut == "copy"
			w.insides.stallOn("SetUplink", cut == "uplink")
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if _, err := w.engine.CreateServer(ctx, spec); err == nil {
				t.Fatal("a cut-off create succeeded")
			}
			w.restart()
			w.images.stall = false
			w.insides.stallOn("SetUplink", false)
			listed := w.listServers("dev")
			if len(listed) != 1 || listed[0].VM != protocol.VMStopped {
				t.Fatalf("listed after the cut: %+v", listed)
			}
			if cut == "copy" && listed[0].State != protocol.ServerCreating {
				t.Fatalf("a create cut in its copy is listed as %s", listed[0].State)
			}
			s := w.mustServer(spec)
			if s.ID != listed[0].ID || s.State != protocol.ServerCreated || s.VM != protocol.VMRunning ||
				slices.Contains(w.files(s.ID), "drive0.raw.part") || size(t, filepath.Join(w.serverHost.Dir, s.ID, "drive0.raw")) != 20<<30 {
				t.Fatalf("finished: %+v, files %v", s, w.files(s.ID))
			}
		})
	}
}

func TestStartFinishesACutOffCreateOfAServerWithoutAName(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.images.stall = true
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := w.engine.CreateServer(ctx, w.spec("dev", "", "198.51.100.10")); err == nil {
		t.Fatal("a cut-off create succeeded")
	}
	w.images.stall = false
	id := w.listServers("dev")[0].ID
	s, err := w.client.StartServer(context.Background(), id)
	if err != nil || s.State != protocol.ServerCreated || s.VM != protocol.VMRunning {
		t.Fatalf("started: %+v, %v", s, err)
	}
}

func TestNextRemoveFinishesACutOffRemove(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	spec := w.spec("dev", "web", "198.51.100.10")
	s := w.mustServer(spec)
	w.insides.failNext("RemoveUplink")
	err := w.client.RemoveServer(context.Background(), s.ID)
	if code(err) != protocol.CodeInternal {
		t.Fatalf("a remove whose uplink stays: %v", err)
	}
	w.restart()
	listed := w.listServers("")
	if len(listed) != 1 || listed[0].State != protocol.ServerRemoving || listed[0].VM != protocol.VMStopped {
		t.Fatalf("listed after the cut: %+v", listed)
	}
	if _, err := w.client.CreateServer(context.Background(), spec); code(err) != protocol.CodeConflict {
		t.Fatalf("a create of a server being removed: %v", err)
	}
	if _, err := w.client.StartServer(context.Background(), s.ID); code(err) != protocol.CodeConflict {
		t.Fatalf("a start of a server being removed: %v", err)
	}
	if err := w.client.RemoveServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.listServers("")) != 0 || w.insides.uplinkCount() != 0 || w.files(s.ID) != nil {
		t.Fatalf("left: %+v, %d uplinks, files %v", w.listServers(""), w.insides.uplinkCount(), w.files(s.ID))
	}
}

func TestANewEngineSeesTheServersRunning(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.restart()
	listed := w.listServers("dev")
	if len(listed) != 1 || listed[0].ID != s.ID || listed[0].VM != protocol.VMRunning || listed[0].MAC != s.MAC ||
		!slices.Equal(listed[0].Drives, s.Drives) || !slices.Equal(listed[0].SSHKeys, s.SSHKeys) {
		t.Fatalf("the new engine lists %+v", listed)
	}
}

func TestStartAfterARebootMakesTheNetworkAgain(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.insides.reboot()
	w.machines.reboot()
	w.restart()
	if listed := w.listServers("dev"); listed[0].VM != protocol.VMStopped {
		t.Fatalf("listed after a reboot: %+v", listed[0])
	}
	started, err := w.client.StartServer(context.Background(), s.ID)
	if err != nil || started.VM != protocol.VMRunning || len(w.insides.names()) != 1 || w.insides.uplinkCount() != 1 {
		t.Fatalf("started: %+v, %v; networks %v, %d uplinks", started, err, w.insides.names(), w.insides.uplinkCount())
	}
}

func TestRemovingANamespaceWhoseServerCannotBeRemovedKeepsIt(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.insides.failNext("RemoveUplink")
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err == nil {
		t.Fatal("the namespace was removed")
	}
	if len(w.insides.names()) != 1 || len(w.list()) != 1 {
		t.Fatal("the network or the namespace went before its server")
	}
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil || len(w.list()) != 0 || len(w.listServers("")) != 0 {
		t.Fatalf("removed again: %v", err)
	}
}

func TestAGuestThatCannotBeAskedHasItsPowerCut(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	a := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	b := w.mustServer(w.spec("dev", "", "198.51.100.11"))
	w.machines.shutdownFailure = errors.New("the VM's QMP socket sent no greeting")
	stopped, err := w.client.StopServer(context.Background(), a.ID)
	if err != nil || stopped.VM != protocol.VMStopped || w.machines.kills != 1 {
		t.Fatalf("stopped %+v, %v, %d kills", stopped, err, w.machines.kills)
	}
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil || len(w.listServers("")) != 0 {
		t.Fatalf("removing the namespace: %v", err)
	}
	if _, running := w.machines.vm(unit(b.ID)); running {
		t.Fatal("b's VM is left")
	}
}

func TestTheSameRequestAgainAnswersTheServer(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	unnamed := w.spec("dev", "", "198.51.100.10")
	first := w.mustServer(unnamed)
	if err := os.Remove(unnamed.Image); err != nil {
		t.Fatal(err)
	}
	again := w.mustServer(unnamed)
	if again.ID != first.ID || len(w.listServers("dev")) != 1 {
		t.Fatalf("the same unnamed request again made %+v beside %+v", again, first)
	}
	other := w.spec("dev", "", "198.51.100.10")
	other.Description = described("Intel Core i5-9600K", 4, first.Drives...)
	if _, err := w.client.CreateServer(context.Background(), other); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "taken by server "+first.ID) {
		t.Fatalf("another request for the address: %v", err)
	}
	named := other
	named.Name, named.Description = "web", unnamed.Description
	if _, err := w.client.CreateServer(context.Background(), named); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), first.ID) {
		t.Fatalf("a named request for the address: %v", err)
	}
}

func TestARequestThatDiffersFromTheNamedServerIsRefused(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	asked := w.spec("dev", "web", "198.51.100.10")
	made := w.mustServer(asked)
	nvme := func(gib int) protocol.Drive { return protocol.Drive{Type: protocol.DriveNVMe, CapacityGiB: gib} }
	ssd, hdd := protocol.Drive{Type: protocol.DriveSSD, CapacityGiB: 100}, protocol.Drive{Type: protocol.DriveHDD, CapacityGiB: 4000}
	for field, change := range map[string]func(*protocol.ServerSpec){
		"image":        func(s *protocol.ServerSpec) { s.Image = w.image("other.img", 4096) },
		"address":      func(s *protocol.ServerSpec) { s.Address = netip.MustParseAddr("198.51.100.11") },
		"resolver":     func(s *protocol.ServerSpec) { s.Resolver = netip.MustParseAddr("198.51.100.53") },
		"SSH keys":     func(s *protocol.ServerSpec) { s.SSHKeys = []string{testKey, testKey + " again"} },
		"CPU":          func(s *protocol.ServerSpec) { s.Description = described("Intel Core i5-9600K", 4, nvme(20), ssd, hdd) },
		"memory":       func(s *protocol.ServerSpec) { s.Description = described("Intel Core i7-6700", 8, nvme(20), ssd, hdd) },
		"drive's size": func(s *protocol.ServerSpec) { s.Description = described("Intel Core i7-6700", 4, nvme(21), ssd, hdd) },
		"drive's type": func(s *protocol.ServerSpec) {
			s.Description = described("Intel Core i7-6700", 4, nvme(20), protocol.Drive{Type: protocol.DriveHDD, CapacityGiB: 100}, hdd)
		},
		"count of drives": func(s *protocol.ServerSpec) { s.Description = described("Intel Core i7-6700", 4, nvme(20), ssd) },
	} {
		other := asked
		change(&other)
		if _, err := w.client.CreateServer(context.Background(), other); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "("+made.ID+") made with another request") {
			t.Errorf("another %s: %v", field, err)
		}
	}
	spelledOut := asked
	spelledOut.Resolver, spelledOut.SSHKeys = made.Resolver, []string{" " + testKey + "\n"}
	if again := w.mustServer(spelledOut); again.ID != made.ID {
		t.Errorf("the same request, its resolver given, made %+v beside %+v", again, made)
	}
}

func TestNoServerInANamespaceStillBeingCreated(t *testing.T) {
	w := newWorld(t)
	w.netd.setStall(true)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := w.engine.Create(ctx, "dev", protocol.NamespaceSpec{Gateways: prefixes("198.51.100.1/24")}); err == nil {
		t.Fatal("a create the network daemon never answered succeeded")
	}
	w.restart()
	w.netd.setStall(false)
	_, err := w.client.CreateServer(context.Background(), w.spec("dev", "", "198.51.100.10"))
	if code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "namespace up dev") {
		t.Fatalf("a server in a namespace being created: %v", err)
	}
	if _, err := w.client.MakeNetwork(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	w.mustServer(w.spec("dev", "", "198.51.100.10"))
}

func TestOtherRequestsGoOnWhileAnImageIsCopied(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.images.stall, w.images.release = true, make(chan struct{})
	slow := w.spec("dev", "slow", "198.51.100.10")
	done := make(chan error, 1)
	go func() {
		_, err := w.client.CreateServer(context.Background(), slow)
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(w.listServers("dev")) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if listed := w.listServers("dev"); len(listed) != 1 || listed[0].State != protocol.ServerCreating {
		t.Fatalf("listed while copying: %+v", listed)
	}
	ctx, cancel := within()
	defer cancel()
	if _, err := w.client.CreateServer(ctx, slow); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "still copying") {
		t.Fatalf("the same create while copying: %v", err)
	}
	if _, err := w.client.Namespaces(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := w.client.RemoveNamespace(context.Background(), "nope"); err != nil {
		t.Fatalf("a change while copying: %v", err)
	}
	close(w.images.release)
	if err := <-done; err != nil {
		t.Fatalf("the create after its copy: %v", err)
	}
	if listed := w.listServers("dev"); listed[0].State != protocol.ServerCreated || listed[0].VM != protocol.VMRunning {
		t.Fatalf("listed after the copy: %+v", listed)
	}
}

func TestResetResetsTheVMInPlaceWithoutAskingTheGuest(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	a := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	b := w.mustServer(w.spec("dev", "", "198.51.100.11"))
	before, _ := w.machines.vm(unit(a.ID))
	for range 2 {
		reset, err := w.client.ResetServer(context.Background(), a.ID)
		if err != nil || reset.VM != protocol.VMRunning {
			t.Fatalf("reset: %+v, %v", reset, err)
		}
	}
	after, _ := w.machines.vm(unit(a.ID))
	if after.resets != 2 || w.machines.shutdowns != 0 || w.machines.kills != 0 || w.machines.starts != 2 || !slices.Equal(after.args, before.args) {
		t.Fatalf("a: %d resets, %d shutdowns, %d kills, %d starts", after.resets, w.machines.shutdowns, w.machines.kills, w.machines.starts)
	}
	if other, running := w.machines.vm(unit(b.ID)); !running || other.resets != 0 {
		t.Fatalf("b: running %v, %d resets", running, other.resets)
	}
}

func TestAResetWhoseQMPSocketDoesNotAnswerCutsThePowerAndStartsAgain(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	a := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	b := w.mustServer(w.spec("dev", "", "198.51.100.11"))
	before, _ := w.machines.vm(unit(a.ID))
	w.machines.resetFailure = errors.New("the VM's QMP socket sent no greeting")
	reset, err := w.client.ResetServer(context.Background(), a.ID)
	if err != nil || reset.VM != protocol.VMRunning {
		t.Fatalf("reset: %+v, %v", reset, err)
	}
	after, _ := w.machines.vm(unit(a.ID))
	if w.machines.shutdowns != 0 || w.machines.kills != 1 || w.machines.starts != 3 || !slices.Equal(after.args, before.args) || w.insides.uplinkCount() != 2 {
		t.Fatalf("%d shutdowns, %d kills, %d starts, %d uplinks; args %q", w.machines.shutdowns, w.machines.kills, w.machines.starts, w.insides.uplinkCount(), after.args)
	}
	if _, running := w.machines.vm(unit(b.ID)); !running {
		t.Fatal("b stopped")
	}
}

func TestAResetOfAServerThatDoesNotRunIsRefused(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	stopped := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	failed := w.mustServer(w.spec("dev", "", "198.51.100.11"))
	if _, err := w.client.StopServer(context.Background(), stopped.ID); err != nil {
		t.Fatal(err)
	}
	w.machines.set(unit(failed.ID), protocol.VMFailed)
	for _, s := range []protocol.Server{stopped, failed} {
		_, err := w.client.ResetServer(context.Background(), s.ID)
		if code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "start it with autark8s-dev server start "+s.ID) {
			t.Fatalf("a reset of %s: %v", s.ID, err)
		}
	}
	if after, _ := w.client.Server(context.Background(), stopped.ID); w.machines.starts != 2 || w.machines.kills != 0 || after.VM != protocol.VMStopped {
		t.Fatalf("%d starts, %d kills, %s", w.machines.starts, w.machines.kills, after.VM)
	}
	if _, err := w.client.ResetServer(context.Background(), "srv-0000"); code(err) != protocol.CodeNotFound {
		t.Fatalf("a reset of a server not recorded: %v", err)
	}
}

func TestAResetOfAServerBeingCreatedOrRemovedIsRefused(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.images.stall = true
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := w.engine.CreateServer(ctx, w.spec("dev", "", "198.51.100.10")); err == nil {
		t.Fatal("a cut-off create succeeded")
	}
	w.images.stall = false
	creating := w.listServers("dev")[0].ID
	if _, err := w.client.ResetServer(context.Background(), creating); code(err) != protocol.CodeConflict ||
		!strings.Contains(err.Error(), "run autark8s-dev server start "+creating+" to finish it") {
		t.Fatalf("a reset of a server being created: %v", err)
	}
	removing := w.mustServer(w.spec("dev", "", "198.51.100.11"))
	w.insides.failNext("RemoveUplink")
	if err := w.client.RemoveServer(context.Background(), removing.ID); err == nil {
		t.Fatal("a remove the network daemon failed succeeded")
	}
	if _, err := w.client.ResetServer(context.Background(), removing.ID); code(err) != protocol.CodeConflict ||
		!strings.Contains(err.Error(), "remove it again to finish") {
		t.Fatalf("a reset of a server being removed: %v", err)
	}
}

func TestAResetOfAStartingServerResetsIt(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	w.machines.set(unit(s.ID), protocol.VMStarting)
	reset, err := w.client.ResetServer(context.Background(), s.ID)
	if err != nil || reset.VM != protocol.VMRunning || w.machines.kills != 1 || w.machines.starts != 2 {
		t.Fatalf("reset: %+v, %v, %d kills, %d starts", reset, err, w.machines.kills, w.machines.starts)
	}
}

func TestAResetOfAStoppingServerSaysToWaitForTheStop(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	w.machines.set(unit(s.ID), protocol.VMStopping)
	_, err := w.client.ResetServer(context.Background(), s.ID)
	if code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "once it has stopped, start it with autark8s-dev server start "+s.ID) {
		t.Fatalf("a reset of a stopping server: %v", err)
	}
	if w.machines.kills != 0 || w.machines.starts != 1 {
		t.Fatalf("%d kills, %d starts", w.machines.kills, w.machines.starts)
	}
}

// notRegular makes a FIFO, a link to it and a socket, and names a device and a folder: paths that are not a regular file.
func notRegular(t *testing.T) map[string]string {
	t.Helper()
	fifo := filepath.Join(t.TempDir(), "image.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "image.link")
	if err := os.Symlink(fifo, link); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(socketDir(t), "image.sock")
	listener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return map[string]string{"a FIFO": fifo, "a link to a FIFO": link, "a socket": sock, "a device": "/dev/null", "a folder": t.TempDir()}
}

func TestACreateRefusesAnImageThatIsNotARegularFileBeforeReadingIt(t *testing.T) {
	for kind, path := range notRegular(t) {
		t.Run(kind, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			w.images.inspected = func(int) {}
			spec := w.spec("dev", "web", "198.51.100.10")
			spec.Image = path
			if _, err := w.client.CreateServer(context.Background(), spec); code(err) != protocol.CodeInvalid {
				t.Fatalf("a create from %s: %v", kind, err)
			}
			if w.images.reads != 0 {
				t.Fatalf("the image was read %d times", w.images.reads)
			}
		})
	}
}

func TestACreateWhoseImageIsNeverReadHoldsUpOnlyItself(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	slow := w.spec("dev", "slow", "198.51.100.10")
	slow.Image = w.image("slow.img", 4096)
	w.images.hang, w.images.hung = slow.Image, make(chan string, 1)
	ctx, leave := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := w.engine.CreateServer(ctx, slow)
		done <- err
	}()
	defer leave()
	<-w.images.hung
	beside := make(chan error, 1)
	go func() {
		_, err := w.engine.CreateServer(context.Background(), w.spec("dev", "web", "198.51.100.11"))
		beside <- err
	}()
	select {
	case err := <-beside:
		if err != nil {
			t.Fatalf("a create beside one whose image is never read: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a create waited on one whose image is never read")
	}
	repeated, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := w.engine.CreateServer(repeated, w.spec("dev", "web", "198.51.100.11")); err != nil {
		t.Fatalf("a repeated create beside one whose image is never read: %v", err)
	}
	leave()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || !strings.Contains(fmt.Sprint(err), slow.Image) {
			t.Fatalf("the create whose image is never read, once its request ended: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the create whose image is never read did not end with its request")
	}
	if listed := w.listServers(""); len(listed) != 1 || listed[0].Name != "web" {
		t.Fatalf("listed: %+v", listed)
	}
}

func TestTheRequestsThatMayCopyAnImageWorkLongest(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	ctx := context.Background()
	near := func(call string, want time.Duration) {
		t.Helper()
		if left := w.machines.left[call]; left > want || left < want-time.Minute {
			t.Errorf("the %s had %v left, want about %v", call, left, want)
		}
	}
	s := w.mustServer(w.spec("dev", "web-1", "198.51.100.10"))
	near("start", copyTimeout)
	if _, err := w.client.StopServer(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	near("shutdown", stopTimeout)
	w.machines.left = nil
	if _, err := w.client.StartServer(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	near("start", copyTimeout)
}

func TestAServerThatRunsOnANetworkThatIsGoneIsStartedOnTheNewOne(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.insides.reboot()
	started, err := w.client.StartServer(context.Background(), s.ID)
	if err != nil || started.VM != protocol.VMRunning {
		t.Fatalf("started: %+v, %v", started, err)
	}
	if w.machines.kills != 1 || w.machines.starts != 2 || w.insides.uplinkCount() != 1 {
		t.Fatalf("%d kills, %d starts, %d uplinks", w.machines.kills, w.machines.starts, w.insides.uplinkCount())
	}
}

func TestAutomaticAddressAfterAnOverlappingCreate(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "192.0.2.1/30", "198.51.100.1/30")
	spec := w.spec("dev", "web", "192.0.2.2")
	spec.Address = netip.Addr{}
	other := spec
	other.Name = "other"
	w.images.reading = func(string) {
		w.images.reading = nil
		s, err := w.engine.CreateServer(t.Context(), other)
		if err != nil || s.Address.String() != "192.0.2.2" {
			t.Errorf("other address %v, %v", s.Address, err)
		}
	}
	s := w.mustServer(spec)
	if s.Address.String() != "198.51.100.2" {
		t.Fatalf("web address %v", s.Address)
	}
	if again := w.mustServer(spec); again.ID != s.ID {
		t.Fatalf("retry made %s", again.ID)
	}
	spec.Name = "third"
	if _, err := w.client.CreateServer(t.Context(), spec); code(err) != protocol.CodeConflict {
		t.Fatalf("full ranges: %v", err)
	}
	spec.Name = ""
	if _, err := w.client.CreateServer(t.Context(), spec); code(err) != protocol.CodeInvalid || !strings.Contains(err.Error(), "--name") {
		t.Fatalf("unnamed: %v", err)
	}
}

func TestRemovingAServerOrItsNamespaceCutsPowerWithoutAsking(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	a := w.mustServer(w.spec("dev", "a", "198.51.100.10"))
	w.mustServer(w.spec("dev", "b", "198.51.100.11"))
	if err := w.client.RemoveServer(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.client.RemoveNamespace(t.Context(), "dev"); err != nil {
		t.Fatal(err)
	}
	if w.machines.shutdowns != 0 || w.machines.kills != 2 {
		t.Fatalf("%d shutdowns, %d kills", w.machines.shutdowns, w.machines.kills)
	}
}
