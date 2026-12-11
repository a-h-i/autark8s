// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// seedLabel is the volume label cloud-init's NoCloud data source looks for.
const seedLabel = "cidata"

// seedFile is one file in the root of a seed drive.
type seedFile struct {
	Name string
	Data []byte
}

// seedConfig is what a server's guest learns from its seed drive at its first boot.
type seedConfig struct {
	InstanceID string
	Hostname   string
	MAC        string
	Address    netip.Prefix
	Gateway    netip.Addr
	Resolver   netip.Addr
	Keys       []string
}

// seedFiles are cloud-init's meta-data, user-data and network-config (version 2) for a server, each as JSON, which
// YAML reads.
func seedFiles(c seedConfig) []seedFile {
	asJSON := func(value any) []byte {
		raw, _ := json.MarshalIndent(value, "", "  ")
		return append(raw, '\n')
	}
	meta := map[string]any{"instance-id": c.InstanceID, "local-hostname": c.Hostname}
	user := map[string]any{
		"disable_root":     false,
		"ssh_pwauth":       false,
		"manage_etc_hosts": true,
		"users":            []any{map[string]any{"name": "root", "ssh_authorized_keys": c.Keys}},
	}
	network := map[string]any{
		"version": 2,
		"ethernets": map[string]any{
			"uplink": map[string]any{
				"match":       map[string]any{"macaddress": strings.ToLower(c.MAC)},
				"addresses":   []string{c.Address.String()},
				"routes":      []any{map[string]any{"to": "0.0.0.0/0", "via": c.Gateway.String()}},
				"nameservers": map[string]any{"addresses": []string{c.Resolver.String()}},
			},
		},
	}
	return []seedFile{
		{Name: "meta-data", Data: asJSON(meta)},
		{Name: "user-data", Data: append([]byte("#cloud-config\n"), asJSON(user)...)},
		{Name: "network-config", Data: asJSON(network)},
	}
}

const sector = 2048

// seedImage is an ISO 9660 file system of one root folder holding the files, with Rock Ridge names, labelled cidata.
// Sectors: 16 system area, the primary volume descriptor, the terminator, two path tables, the root folder, then each
// file from a sector of its own.
func seedImage(files []seedFile) []byte {
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b seedFile) int { return strings.Compare(isoName(a.Name), isoName(b.Name)) })
	const rootSector = 20
	next := rootSector + 1
	starts := make([]int, len(files))
	for i, f := range files {
		starts[i] = next
		next += (len(f.Data) + sector - 1) / sector
		if len(f.Data) == 0 {
			next++
		}
	}
	image := make([]byte, next*sector)

	var root []byte
	self := append(append(sp(), px(0o40555, 2)...), er()...)
	root = append(root, dirRecord(rootSector, sector, true, "\x00", self)...)
	root = append(root, dirRecord(rootSector, sector, true, "\x01", px(0o40555, 2))...)
	for i, f := range files {
		root = append(root, dirRecord(starts[i], len(f.Data), false, isoName(f.Name), append(px(0o100444, 1), nm(f.Name)...))...)
	}
	copy(image[rootSector*sector:], root)
	for i, f := range files {
		copy(image[starts[i]*sector:], f.Data)
	}

	pvd := image[16*sector : 17*sector]
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	pvd[6] = 1
	copy(pvd[8:40], pad("LINUX", 32))
	copy(pvd[40:72], pad(seedLabel, 32))
	both32(pvd[80:], uint32(next))
	both16(pvd[120:], 1)
	both16(pvd[124:], 1)
	both16(pvd[128:], sector)
	both32(pvd[132:], 10)
	binary.LittleEndian.PutUint32(pvd[140:], 18)
	binary.BigEndian.PutUint32(pvd[148:], 19)
	copy(pvd[156:190], dirRecord(rootSector, sector, true, "\x00", nil))
	for _, field := range [][2]int{{190, 318}, {318, 446}, {446, 574}, {574, 702}, {702, 739}, {739, 776}, {776, 813}} {
		copy(pvd[field[0]:field[1]], pad("", field[1]-field[0]))
	}
	for _, at := range []int{813, 830, 847, 864} {
		copy(pvd[at:at+16], "0000000000000000")
	}
	copy(pvd[813:829], "2026010100000000")
	copy(pvd[830:846], "2026010100000000")
	pvd[881] = 1

	terminator := image[17*sector : 18*sector]
	terminator[0] = 255
	copy(terminator[1:], "CD001")
	terminator[6] = 1

	little := image[18*sector:]
	little[0] = 1
	binary.LittleEndian.PutUint32(little[2:], rootSector)
	binary.LittleEndian.PutUint16(little[6:], 1)
	big := image[19*sector:]
	big[0] = 1
	binary.BigEndian.PutUint32(big[2:], rootSector)
	binary.BigEndian.PutUint16(big[6:], 1)
	return image
}

// dirRecord is a directory record: its extent, its length, whether it is a folder, its ISO 9660 name and its system use
// entries.
func dirRecord(extent, length int, folder bool, name string, systemUse []byte) []byte {
	size := 33 + len(name)
	if size%2 == 1 {
		size++
	}
	r := make([]byte, size, size+len(systemUse)+1)
	both32(r[2:], uint32(extent))
	both32(r[10:], uint32(length))
	copy(r[18:25], []byte{126, 1, 1, 0, 0, 0, 0})
	if folder {
		r[25] = 2
	}
	both16(r[28:], 1)
	r[32] = byte(len(name))
	copy(r[33:], name)
	r = append(r, systemUse...)
	if len(r)%2 == 1 {
		r = append(r, 0)
	}
	r[0] = byte(len(r))
	return r
}

// sp is the System Use Sharing Protocol's indicator, in the root's own record.
func sp() []byte { return []byte{'S', 'P', 7, 1, 0xbe, 0xef, 0} }

// er names the Rock Ridge extension, in the root's own record.
func er() []byte {
	id, description, source := "RRIP_1991A", "THE ROCK RIDGE INTERCHANGE PROTOCOL", "AUTARK8S-DEV"
	e := []byte{'E', 'R', byte(8 + len(id) + len(description) + len(source)), 1, byte(len(id)), byte(len(description)), byte(len(source)), 1}
	return append(append(append(e, id...), description...), source...)
}

// px is a Rock Ridge file mode and link count, owned by root.
func px(mode, links uint32) []byte {
	p := make([]byte, 36)
	copy(p, []byte{'P', 'X', 36, 1})
	both32(p[4:], mode)
	both32(p[12:], links)
	return p
}

// nm is a file's Rock Ridge name.
func nm(name string) []byte {
	return append([]byte{'N', 'M', byte(5 + len(name)), 1, 0}, name...)
}

// isoName is a file's plain ISO 9660 name, eight upper-case characters and a version, for readers without Rock Ridge.
func isoName(name string) string {
	base := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		default:
			return '_'
		}
	}, name)
	if len(base) > 8 {
		base = base[:8]
	}
	return fmt.Sprintf("%s.;1", base)
}

func pad(text string, n int) string {
	return text + strings.Repeat(" ", n-len(text))
}

func both16(b []byte, v uint16) {
	binary.LittleEndian.PutUint16(b, v)
	binary.BigEndian.PutUint16(b[2:], v)
}

func both32(b []byte, v uint32) {
	binary.LittleEndian.PutUint32(b, v)
	binary.BigEndian.PutUint32(b[4:], v)
}
