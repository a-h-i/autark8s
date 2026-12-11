// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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

// spec is a server's request in a namespace, with an NVMe drive for the image and an SSD and an HDD beside it.
func (w *world) spec(namespace, name, address string) protocol.ServerSpec {
	return protocol.ServerSpec{
		Namespace: namespace,
		Name:      name,
		Image:     w.image("base.img", 4096),
		MemoryMiB: 2048,
		CPUs:      2,
		Drives: []protocol.Drive{
			{Type: protocol.DriveNVMe, CapacityGiB: 20, Model: "EXAMPLE NVME", Serial: "S0001"},
			{Type: protocol.DriveSSD, CapacityGiB: 100, Model: "EXAMPLE SSD"},
			{Type: protocol.DriveHDD, CapacityGiB: 4000},
		},
		Address: netip.MustParseAddr(address),
		SSHKeys: []string{testKey},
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
	entries, _ := os.ReadDir(filepath.Join(w.servers.Dir, id))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func size(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func TestServerCreateListStopStartRemove(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "web-1", "198.51.100.10"))
	if s.State != protocol.ServerCreated || s.VM != protocol.VMRunning || !strings.HasPrefix(s.ID, "srv-") ||
		s.Gateway != netip.MustParsePrefix("198.51.100.1/24") || s.Resolver != DefaultResolver {
		t.Fatalf("created: %+v", s)
	}
	if image, _ := os.ReadFile(s.Image); !bytes.Equal(image, bytes.Repeat([]byte{0x5a}, 4096)) {
		t.Fatal("the image was changed")
	}
	dir := filepath.Join(w.servers.Dir, s.ID)
	if files := w.files(s.ID); !slices.Equal(files, []string{"drive0.raw", "drive1.raw", "drive2.raw", "efivars.fd", "seed.iso"}) {
		t.Fatalf("the server's folder holds %v", files)
	}
	drive0, _ := os.ReadFile(filepath.Join(dir, "drive0.raw")) // sparse: 20 GiB on disk is a few blocks
	if int64(len(drive0)) != 20<<30 || !bytes.Equal(drive0[:4096], bytes.Repeat([]byte{0x5a}, 4096)) || drive0[4096] != 0 {
		t.Fatalf("drive0 is %d bytes and does not start with the image", len(drive0))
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
	tap := "tap,id=uplink,ifname=a8s" + strconv.Itoa(ns.Network) + "-h0,script=no,downscript=no"
	for _, want := range []string{tap, "virtio-net-pci,netdev=uplink,mac=" + s.MAC, "2048M",
		"file=" + filepath.Join(dir, "seed.iso") + ",if=none,id=seed,format=raw,readonly=on,media=cdrom",
		"file," + "id=console,path=" + filepath.Join(dir, "console.log") + ",append=on"} {
		if !slices.Contains(vm.args, want) {
			t.Fatalf("QEMU's arguments lack %q: %q", want, vm.args)
		}
	}
	if w.netd.uplinkCount() != 1 {
		t.Fatalf("the network daemon holds %d uplinks", w.netd.uplinkCount())
	}

	listed := w.listServers("")
	if len(listed) != 1 || listed[0].ID != s.ID || listed[0].Name != "web-1" || listed[0].Namespace != "dev" || listed[0].VM != protocol.VMRunning ||
		listed[0].Drives[1].Serial == "" || listed[0].Drives[0].Serial != "S0001" {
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
	if _, running := w.machines.vm(unit(s.ID)); running || w.netd.uplinkCount() != 0 || len(w.listServers("")) != 0 {
		t.Fatalf("left after remove: unit %v, %d uplinks, %+v", running, w.netd.uplinkCount(), w.listServers(""))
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
	if err != nil || stopped.VM != protocol.VMStopped || w.machines.kills != 1 || time.Since(began) < w.servers.StopLimit {
		t.Fatalf("stopped %+v, %v, %d kills, after %s", stopped, err, w.machines.kills, time.Since(began))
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

func TestServersOfTwoNamespacesSideBySide(t *testing.T) {
	w := newWorld(t)
	a := w.mustCreate("a", "198.51.100.1/24")
	b := w.mustCreate("b", "203.0.113.1/24")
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
	if _, ok := w.netd.network(a.Network); ok {
		t.Fatal("a's network is left")
	}
	listed := w.listServers("")
	if len(listed) != 1 || listed[0].ID != sb.ID || listed[0].VM != protocol.VMRunning || len(w.files(sb.ID)) != 5 || w.netd.uplinkCount() != 1 {
		t.Fatalf("b's server after removing a: %+v, files %v, %d uplinks", listed, w.files(sb.ID), w.netd.uplinkCount())
	}
	if _, ok := w.netd.network(b.Network); !ok {
		t.Fatal("b's network is gone")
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
	for name, change := range map[string]func(s *protocol.ServerSpec){
		"no namespace":         func(s *protocol.ServerSpec) { s.Namespace = "nope" },
		"more memory":          func(s *protocol.ServerSpec) { s.MemoryMiB = 9000 },
		"more CPUs":            func(s *protocol.ServerSpec) { s.CPUs = 5 },
		"a small first drive":  func(s *protocol.ServerSpec) { s.Image = w.image("big.img", 4096); s.Drives[0].CapacityGiB = 0 },
		"a folder as image":    func(s *protocol.ServerSpec) { s.Image = w.dir },
		"a relative image":     func(s *protocol.ServerSpec) { s.Image = "base.img" },
		"a multicast MAC":      func(s *protocol.ServerSpec) { s.MAC = "01:00:5e:00:00:01" },
		"no key":               func(s *protocol.ServerSpec) { s.SSHKeys = nil },
		"a private key":        func(s *protocol.ServerSpec) { s.SSHKeys = []string{"-----BEGIN OPENSSH PRIVATE KEY-----"} },
		"two keys in one":      func(s *protocol.ServerSpec) { s.SSHKeys = []string{testKey + "\n" + testKey} },
		"a model with a tab":   func(s *protocol.ServerSpec) { s.Drives[1].Model = "EXAMPLE\tSSD" },
		"a long serial":        func(s *protocol.ServerSpec) { s.Drives[1].Serial = strings.Repeat("S", 21) },
		"a floppy":             func(s *protocol.ServerSpec) { s.Drives[1].Type = "floppy" },
		"a name with capitals": func(s *protocol.ServerSpec) { s.Name = "Web" },
		"an IPv6 resolver":     func(s *protocol.ServerSpec) { s.Resolver = netip.MustParseAddr("2001:db8::1") },
		"a backing file": func(s *protocol.ServerSpec) {
			s.Image = backed
			w.images.backing = "/home/someone/base.qcow2"
		},
	} {
		spec := w.spec("dev", "", "198.51.100.10")
		change(&spec)
		_, err := w.client.CreateServer(context.Background(), spec)
		w.images.backing = ""
		if err == nil || source(err) != protocol.SourceEngine {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(w.listServers("")) != 0 || w.machines.starts != 0 {
		t.Fatalf("a refused request made a server: %+v", w.listServers(""))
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
	spec.MemoryMiB = 4096
	if _, err := w.client.CreateServer(context.Background(), spec); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), first.ID) {
		t.Fatalf("a create with other memory under the same name: %v", err)
	}
	unnamed := w.spec("dev", "", "198.51.100.11")
	if a, b := w.mustServer(unnamed), w.mustServer(w.spec("dev", "", "198.51.100.12")); a.ID == b.ID || a.MAC == b.MAC {
		t.Fatalf("two servers share an ID or a MAC: %+v, %+v", a, b)
	}
}

func TestMadeMACsAreLocallyAdministered(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "", "198.51.100.10"))
	if !strings.HasPrefix(s.MAC, "02:") || len(s.MAC) != 17 {
		t.Fatalf("made the MAC %s", s.MAC)
	}
	spec := w.spec("dev", "", "198.51.100.11")
	spec.MAC = strings.ToUpper(s.MAC)
	if _, err := w.client.CreateServer(context.Background(), spec); code(err) != protocol.CodeConflict {
		t.Fatalf("a MAC another server holds: %v", err)
	}
}

func TestNextRequestFinishesACutOffCreate(t *testing.T) {
	for _, cut := range []string{"copy", "uplink"} {
		t.Run(cut, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			spec := w.spec("dev", "web", "198.51.100.10")
			w.images.stall, w.netd.uplinkStall = cut == "copy", cut == "uplink"
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if _, err := w.engine.CreateServer(ctx, spec); err == nil {
				t.Fatal("a cut-off create succeeded")
			}
			w.restart()
			w.images.stall = false
			w.netd.mu.Lock()
			w.netd.uplinkStall = false
			w.netd.mu.Unlock()
			listed := w.listServers("dev")
			if len(listed) != 1 || listed[0].VM != protocol.VMStopped {
				t.Fatalf("listed after the cut: %+v", listed)
			}
			if cut == "copy" && listed[0].State != protocol.ServerCreating {
				t.Fatalf("a create cut in its copy is listed as %s", listed[0].State)
			}
			s := w.mustServer(spec)
			if s.ID != listed[0].ID || s.State != protocol.ServerCreated || s.VM != protocol.VMRunning ||
				slices.Contains(w.files(s.ID), "drive0.raw.part") || size(t, filepath.Join(w.servers.Dir, s.ID, "drive0.raw")) != 20<<30 {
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
	w.netd.uplinkRemoveFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"}
	err := w.client.RemoveServer(context.Background(), s.ID)
	if source(err) != protocol.SourceNetd {
		t.Fatalf("a remove the network daemon failed: %v", err)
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
	if len(w.listServers("")) != 0 || w.netd.uplinkCount() != 0 || w.files(s.ID) != nil {
		t.Fatalf("left: %+v, %d uplinks, files %v", w.listServers(""), w.netd.uplinkCount(), w.files(s.ID))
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
	w.netd.reboot()
	w.machines.reboot()
	w.restart()
	if listed := w.listServers("dev"); listed[0].VM != protocol.VMStopped {
		t.Fatalf("listed after a reboot: %+v", listed[0])
	}
	started, err := w.client.StartServer(context.Background(), s.ID)
	if err != nil || started.VM != protocol.VMRunning || len(w.netd.mine()) != 1 || w.netd.uplinkCount() != 1 {
		t.Fatalf("started: %+v, %v; networks %v, %d uplinks", started, err, w.netd.mine(), w.netd.uplinkCount())
	}
}

func TestRemovingANamespaceWhoseServerCannotBeRemovedKeepsIt(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24")
	w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.netd.uplinkRemoveFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"}
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err == nil {
		t.Fatal("the namespace was removed")
	}
	if _, ok := w.netd.network(ns.Network); !ok || len(w.list()) != 1 {
		t.Fatal("the network or the namespace went before its server")
	}
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil || len(w.list()) != 0 || len(w.listServers("")) != 0 {
		t.Fatalf("removed again: %v", err)
	}
}
