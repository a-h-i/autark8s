// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	_ "embed"
	"reflect"
	"strings"
	"testing"
)

// A dedicated server: four cores of two threads, one NVMe drive, two HDDs and a RAID device on them.
//
//go:embed testdata/hardware-dedicated.txt
var dedicatedServer []byte

func TestParseHardwareReadsADedicatedServer(t *testing.T) {
	hw, cpus, err := parseHardware(dedicatedServer, "198.51.100.10")
	if err != nil {
		t.Fatal(err)
	}
	want := Hardware{
		MemoryMiB: 64081,
		Uplink:    Uplink{MAC: "00:00:5e:00:53:54", Prefix: 26, Gateway: "198.51.100.1"},
		Drives: []Drive{
			{ID: "ata-EXAMPLE_HDD_2TB_S0000001", CapacityGiB: 1863, Type: "hdd", Model: "EXAMPLE HDD 2TB"},
			{ID: "ata-EXAMPLE_HDD_2TB_S0000002", CapacityGiB: 1863, Type: "hdd", Model: "EXAMPLE HDD 2TB B"},
			{ID: "nvme-EXAMPLE_NVME_512GB_S0000001", CapacityGiB: 476, Type: "nvme", Model: "EXAMPLE NVME 512GB"},
		},
	}
	if !reflect.DeepEqual(hw, want) {
		t.Errorf("got  %+v\nwant %+v", hw, want)
	}
	if want := CPUsUpTo(8); !reflect.DeepEqual(cpus, want) {
		t.Errorf("CPUs %v, want %v", cpus, want)
	}
}

// A Debian 13 genericcloud VM: three NVMe drives and the cloud-init seed on a SATA CD-ROM.
//
//go:embed testdata/hardware-debian-cloud.txt
var cloudVM []byte

func TestParseHardwareReadsACloudImageAndLeavesOutItsSeedDrive(t *testing.T) {
	hw, cpus, err := parseHardware(cloudVM, "10.0.2.15")
	if err != nil {
		t.Fatal(err)
	}
	want := Hardware{
		MemoryMiB: 3917,
		Uplink:    Uplink{MAC: "52:54:00:00:53:01", Prefix: 24, Gateway: "10.0.2.2"},
		Drives: []Drive{
			{ID: "nvme-QEMU_NVMe_Ctrl_VMDATA0001", CapacityGiB: 2, Type: "nvme", Model: "QEMU NVMe Ctrl"},
			{ID: "nvme-QEMU_NVMe_Ctrl_VMDATA0002", CapacityGiB: 2, Type: "nvme", Model: "QEMU NVMe Ctrl"},
			{ID: "nvme-QEMU_NVMe_Ctrl_VMSYS0001", CapacityGiB: 14, Type: "nvme", Model: "QEMU NVMe Ctrl"},
		},
	}
	if !reflect.DeepEqual(hw, want) {
		t.Errorf("got  %+v\nwant %+v", hw, want)
	}
	if want := CPUsUpTo(2); !reflect.DeepEqual(cpus, want) {
		t.Errorf("CPUs %v, want %v", cpus, want)
	}
}

func TestParseHardwareLeavesOutAPrefixOrGatewayTheServerDoesNotHave(t *testing.T) {
	for name, c := range map[string]struct {
		from, to string
		want     Uplink
	}{
		"the card holds another address": {`"local":"198.51.100.10"`, `"local":"10.0.0.10"`, Uplink{MAC: "00:00:5e:00:53:54", Gateway: "198.51.100.1"}},
		"another card holds the address": {`"ifname":"enp0s31f6","addr_info"`, `"ifname":"eth9","addr_info"`, Uplink{MAC: "00:00:5e:00:53:54", Gateway: "198.51.100.1"}},
		"a route without a gateway":      {`"gateway":"198.51.100.1",`, ``, Uplink{MAC: "00:00:5e:00:53:54", Prefix: 26}},
	} {
		hw, _, err := parseHardware([]byte(strings.Replace(string(dedicatedServer), c.from, c.to, 1)), "198.51.100.10")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if hw.Uplink != c.want {
			t.Errorf("%s: read as %+v, want %+v", name, hw.Uplink, c.want)
		}
	}
}

func TestParseHardwareReadsTheCardOfABridge(t *testing.T) {
	const card = `"address":"00:00:5e:00:53:54"`
	bridge := func(ports string) []byte {
		out := strings.NewReplacer(
			`"dev":"enp0s31f6"`, `"dev":"vmbr0"`,
			`"ifname":"enp0s31f6","addr_info"`, `"ifname":"vmbr0","addr_info"`,
			"== links\n[", `== links
[{"ifname":"vmbr0","address":"02:00:00:00:00:01","linkinfo":{"info_kind":"bridge"}},
{"ifname":"tap0","address":"02:00:00:00:00:01","master":"vmbr0","linkinfo":{"info_kind":"tun","info_slave_kind":"bridge"}},`+ports,
		).Replace(string(dedicatedServer))
		return []byte(out)
	}
	for name, c := range map[string]struct {
		ports string
		want  Uplink
		why   []string
	}{
		"one card": {
			`{"ifname":"eno1","address":"02:00:00:00:00:09","permaddr":"00:00:5e:00:53:54","master":"vmbr0","linkinfo":{"info_slave_kind":"bridge"}},`,
			Uplink{MAC: "00:00:5e:00:53:54", Prefix: 26, Gateway: "198.51.100.1"}, nil,
		},
		"two cards": {
			`{"ifname":"eno1",` + card + `,"master":"vmbr0"},{"ifname":"eno2","address":"00:00:5e:00:53:55","master":"vmbr0"},`,
			Uplink{}, []string{"vmbr0", "eno1 (00:00:5e:00:53:54)", "eno2 (00:00:5e:00:53:55)"},
		},
		"a bond": {
			`{"ifname":"eno1",` + card + `,"master":"bond0"},{"ifname":"bond0",` + card + `,"master":"vmbr0","linkinfo":{"info_kind":"bond"}},`,
			Uplink{}, []string{"vmbr0", "no network card"},
		},
	} {
		hw, _, err := parseHardware(bridge(c.ports), "198.51.100.10")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if hw.Uplink != c.want || (hw.NoUplink == "") != (c.why == nil) {
			t.Errorf("%s: read as %+v (%q), want %+v", name, hw.Uplink, hw.NoUplink, c.want)
		}
		for _, text := range c.why {
			if !strings.Contains(hw.NoUplink, text) {
				t.Errorf("%s: %q lacks %q", name, hw.NoUplink, text)
			}
		}
	}
}

func TestParseHardwareReadsAnAddressWithAPrefixOf32(t *testing.T) {
	out := strings.NewReplacer(`"198.51.100.10","prefixlen":26`, `"198.51.100.10","prefixlen":32`, `"flags":[]`, `"flags":["onlink"]`).Replace(string(dedicatedServer))
	hw, _, err := parseHardware([]byte(out), "198.51.100.10")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Uplink{MAC: "00:00:5e:00:53:54", Prefix: 32, Gateway: "198.51.100.1"}); hw.Uplink != want {
		t.Errorf("read as %+v, want %+v", hw.Uplink, want)
	}
}

func TestParseHardwareLeavesOutAZramDisk(t *testing.T) {
	first := `{"blockdevices": [`
	out := strings.Replace(string(dedicatedServer), first, first+`{"name": "zram0", "size": 8589934592, "rota": false, "model": null, "type": "disk", "tran": null},`, 1)
	hw, _, err := parseHardware([]byte(out), "198.51.100.10")
	if err != nil {
		t.Fatal(err)
	}
	if len(hw.Drives) != 3 {
		t.Errorf("drives read as %+v, want the server's three", hw.Drives)
	}
}

func TestParseHardwareReadsAnOlderLsblk(t *testing.T) {
	out := strings.Replace(string(dedicatedServer),
		`{"name": "sda", "size": 2000398934016, "rota": true,`,
		`{"name": "sda", "size": "2000398934016", "rota": "1",`, 1)
	hw, _, err := parseHardware([]byte(out), "198.51.100.10")
	if err != nil {
		t.Fatal(err)
	}
	if d := hw.Drives[0]; d.CapacityGiB != 1863 || d.Type != "hdd" {
		t.Errorf("sda read as %+v", d)
	}
}

func TestParseHardwareNamesADriveByAWWNOrSCSILinkWhenItHasNoOther(t *testing.T) {
	nvme := "nvme-EXAMPLE_NVME_512GB_S0000001 nvme0n1\n"
	for name, c := range map[string]struct{ links, want string }{
		"a kept link over wwn and scsi": {"scsi-0EXAMPLE_S0000001 nvme0n1\nwwn-0x5000000000000001 nvme0n1\n" + nvme, "nvme-EXAMPLE_NVME_512GB_S0000001"},
		"wwn over scsi":                 {"scsi-0EXAMPLE_S0000001 nvme0n1\nwwn-0x5000000000000001 nvme0n1\n", "wwn-0x5000000000000001"},
		"scsi":                          {"scsi-0EXAMPLE_S0000001 nvme0n1\n", "scsi-0EXAMPLE_S0000001"},
	} {
		hw, _, err := parseHardware([]byte(strings.Replace(string(dedicatedServer), nvme, c.links, 1)), "198.51.100.10")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, d := range hw.Drives {
			if d.Model == "EXAMPLE NVME 512GB" && d.ID != c.want {
				t.Errorf("%s: the NVMe drive is named %s, want %s", name, d.ID, c.want)
			}
		}
	}
}

func TestParseHardwareRefusesADriveWithoutALink(t *testing.T) {
	out := strings.Replace(string(dedicatedServer), "nvme-EXAMPLE_NVME_512GB_S0000001 nvme0n1\n", "", 1)
	_, _, err := parseHardware([]byte(out), "198.51.100.10")
	if err == nil || !strings.Contains(err.Error(), "nvme0n1") {
		t.Errorf("err = %v, want one naming nvme0n1", err)
	}
}

func TestParseHardwareRefusesOutputItCannotRead(t *testing.T) {
	for name, change := range map[string][2]string{
		"no memory":        {"MemTotal:", "MemSomething:"},
		"no default route": {`[{"dst":"default","gateway":"198.51.100.1","dev":"enp0s31f6","protocol":"static","flags":[]}]`, `[]`},
		"no uplink link":   {`"ifname":"enp0s31f6"`, `"ifname":"eth9"`},
		"no CPUs":          {"0,0\n1,1\n2,2\n3,3\n4,0\n5,1\n6,2\n7,3\n", ""},
		"no drives":        {`"type": "disk"`, `"type": "rom"`},
	} {
		out := strings.ReplaceAll(string(dedicatedServer), change[0], change[1])
		if _, _, err := parseHardware([]byte(out), "198.51.100.10"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The hardware block of the dedicated server, as a host file holds it.
//
//go:embed testdata/host-hardware-dedicated.yaml
var dedicatedHardwareBlock string

func TestHostTextHoldsTheHardwareItWasGiven(t *testing.T) {
	hw, cpus, err := parseHardware(dedicatedServer, "198.51.100.10")
	if err != nil {
		t.Fatal(err)
	}
	got, err := HostText(Host{Name: "host-1", Region: "fsn1.hetzner", Address: "198.51.100.10", CPUs: cpus, Hardware: hw})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(got), dedicatedHardwareBlock) {
		t.Errorf("the file ends:\n%s\nwant:\n%s", got, dedicatedHardwareBlock)
	}
	if !strings.Contains(string(got), "  shared: [0, 1, 2, 3, 4, 5, 6, 7]\n") {
		t.Errorf("not every CPU is shared:\n%s", got)
	}
}
