// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// hardwareScript prints what parseHardware reads, in sections that each start with a line `== <name>`.
//
//go:embed hardware.sh
var hardwareScript string

// Hardware is a host file's hardware block.
type Hardware struct {
	MemoryMiB int    `yaml:"memory_mib"`
	Uplink    Uplink `yaml:"uplink,omitempty"`
	// NoUplink says why Uplink is empty when the server's network does not tell which card it is.
	NoUplink string  `yaml:"-"`
	Drives   []Drive `yaml:"drives,omitempty"`
}

// Uplink is a host file's hardware.uplink: the network card that carries the default route.
type Uplink struct {
	MAC string `yaml:"mac"`
	// Prefix is the length of the prefix the card holds the host's address with, or 0 when the card doesn't hold it.
	Prefix int `yaml:"prefix,omitempty"`
	// Gateway is the default route's IPv4 gateway, or empty when the route has none.
	Gateway string `yaml:"gateway,omitempty"`
}

// Drive is one entry of a host file's hardware.drives.
type Drive struct {
	ID          string `yaml:"id"`
	CapacityGiB int    `yaml:"capacity_gib"`
	Type        string `yaml:"type"`
	Model       string `yaml:"model"`
}

// ReadHardware reads the hardware of the server at address over SSH as root, with the system's ssh,
// and its CPU numbers as lscpu lists them, counting threads.
func ReadHardware(ctx context.Context, address string, stderr io.Writer) (Hardware, []int, error) {
	return readHardware(ctx, address, stderr, openssh.Options())
}

// ReadTrustedHardware requires an already trusted key and noninteractive authentication.
func ReadTrustedHardware(ctx context.Context, address string, stderr io.Writer) (Hardware, []int, error) {
	return readHardware(ctx, address, stderr, openssh.Options("-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes", "-o", "UpdateHostKeys=no"))
}

func readHardware(ctx context.Context, address string, stderr io.Writer, options []string) (Hardware, []int, error) {
	if err := topology.CheckIPv4(address); err != nil {
		return Hardware{}, nil, err
	}
	var out bytes.Buffer
	ssh := exec.CommandContext(ctx, "ssh", append(options, "root@"+address, "sh -s")...)
	ssh.Stdin = strings.NewReader(hardwareScript)
	ssh.Stdout = &out
	ssh.Stderr = stderr
	if err := ssh.Run(); err != nil {
		return Hardware{}, nil, fmt.Errorf("cannot read the hardware of root@%s over SSH: %w", address, err)
	}
	hw, cpus, err := parseHardware(out.Bytes(), address)
	if err != nil {
		return Hardware{}, nil, fmt.Errorf("root@%s: %w", address, err)
	}
	if hw.NoUplink != "" {
		fmt.Fprintf(stderr, "no hardware.uplink written: %s\n", hw.NoUplink)
	}
	return hw, cpus, nil
}

// parseHardware reads the output of hardwareScript on the server at address: the hardware block and the CPU numbers.
func parseHardware(out []byte, address string) (Hardware, []int, error) {
	s := sections(out)
	var hw Hardware
	var err error
	if hw.MemoryMiB, err = memoryMiB(s["meminfo"]); err != nil {
		return Hardware{}, nil, err
	}
	ids, err := cpus(s["cpus"])
	if err != nil {
		return Hardware{}, nil, err
	}
	if hw.Uplink, hw.NoUplink, err = uplink(s["route"], s["links"], s["addresses"], address); err != nil {
		return Hardware{}, nil, err
	}
	if hw.Drives, err = drives(s["drives"], s["by-id"]); err != nil {
		return Hardware{}, nil, err
	}
	return hw, ids, nil
}

func sections(out []byte) map[string]string {
	s := map[string]string{}
	name := ""
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 1<<20), 1<<24)
	for scanner.Scan() {
		line := scanner.Text()
		if rest, ok := strings.CutPrefix(line, "== "); ok {
			name = rest
			continue
		}
		s[name] += line + "\n"
	}
	return s
}

func memoryMiB(meminfo string) (int, error) {
	for _, line := range strings.Split(meminfo, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "MemTotal:" {
			kib, err := strconv.Atoi(f[1])
			if err != nil {
				return 0, fmt.Errorf("MemTotal %q in /proc/meminfo is not a number", f[1])
			}
			return kib / 1024, nil
		}
	}
	return 0, errors.New("no MemTotal in /proc/meminfo")
}

func cpus(lscpu string) ([]int, error) {
	var ids []int
	for _, line := range strings.Split(lscpu, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, err := strconv.Atoi(strings.SplitN(line, ",", 2)[0])
		if err != nil {
			return nil, fmt.Errorf("lscpu's line %q has no CPU number", line)
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, errors.New("no CPUs in lscpu's output")
	}
	sort.Ints(ids)
	return ids, nil
}

// link is one device of ip's JSON.
type link struct {
	Ifname, Address, Permaddr, Master string
	Linkinfo                          struct {
		Kind string `json:"info_kind"`
	}
}

// mac is the link's permanent MAC, which ip names only when the link uses another.
func (l link) mac() string { return cmp.Or(l.Permaddr, l.Address) }

// uplink is the network card that carries the default route. On a bridge that is the bridge's one card, as the bridge's
// own MAC can be that of another port; without exactly one, it is empty and the text says why.
func uplink(route, links, addresses, address string) (Uplink, string, error) {
	var routes []struct{ Dev, Gateway string }
	if err := json.Unmarshal([]byte(route), &routes); err != nil || len(routes) == 0 || routes[0].Dev == "" {
		return Uplink{}, "", errors.New("no default route")
	}
	var nics []link
	if err := json.Unmarshal([]byte(links), &nics); err != nil {
		return Uplink{}, "", fmt.Errorf("ip link's output: %w", err)
	}
	var holders []struct {
		Ifname   string
		AddrInfo []struct {
			Local     string
			Prefixlen int
		} `json:"addr_info"`
	}
	if err := json.Unmarshal([]byte(addresses), &holders); err != nil {
		return Uplink{}, "", fmt.Errorf("ip address's output: %w", err)
	}
	up := Uplink{Gateway: routes[0].Gateway}
	for _, holder := range holders {
		for _, held := range holder.AddrInfo {
			if holder.Ifname == routes[0].Dev && held.Local == address {
				up.Prefix = held.Prefixlen
			}
		}
	}
	at := slices.IndexFunc(nics, func(l link) bool { return l.Ifname == routes[0].Dev })
	if at < 0 {
		return Uplink{}, "", fmt.Errorf("no link %s, which the default route goes through", routes[0].Dev)
	}
	card := nics[at]
	if card.Linkinfo.Kind == "bridge" {
		var cards []link
		for _, port := range nics {
			if port.Master == card.Ifname && port.Linkinfo.Kind == "" {
				cards = append(cards, port)
			}
		}
		if len(cards) != 1 {
			return Uplink{}, bridgeWithoutOneCard(card.Ifname, cards), nil
		}
		card = cards[0]
	}
	if up.MAC = card.mac(); up.MAC == "" {
		return Uplink{}, "", nil // A host file names no uplink without a MAC.
	}
	return up, "", nil
}

func bridgeWithoutOneCard(bridge string, cards []link) string {
	if len(cards) == 0 {
		return fmt.Sprintf("the default route goes through the bridge %s, which no network card is directly in", bridge)
	}
	names := make([]string, len(cards))
	for i, card := range cards {
		names[i] = fmt.Sprintf("%s (%s)", card.Ifname, card.mac())
	}
	return fmt.Sprintf("the default route goes through the bridge %s, which has several network cards: %s. Write the one that is cabled to the gateway yourself", bridge, strings.Join(names, ", "))
}

// lsblkDevice is one device of lsblk's JSON, whose numbers and booleans older versions print as strings.
type lsblkDevice struct {
	Name  string
	Size  json.RawMessage
	Rota  json.RawMessage
	Model *string
	Type  string
	Tran  *string
}

func drives(lsblk, byID string) ([]Drive, error) {
	var listed struct{ Blockdevices []lsblkDevice }
	if err := json.Unmarshal([]byte(lsblk), &listed); err != nil {
		return nil, fmt.Errorf("lsblk's output: %w", err)
	}
	ids := diskLinks(byID)
	var found []Drive
	for _, d := range listed.Blockdevices {
		// A zram disk is compressed memory that the system swaps to.
		if d.Type != "disk" || strings.HasPrefix(d.Name, "zram") {
			continue
		}
		size, err := strconv.ParseInt(strings.Trim(string(d.Size), `"`), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("the size of %s, %s, is not a number", d.Name, d.Size)
		}
		id := ids[d.Name]
		if id == "" {
			return nil, fmt.Errorf("disk %s has no link in /dev/disk/by-id to name it by", d.Name)
		}
		drive := Drive{ID: id, CapacityGiB: int(size >> 30), Type: "ssd"}
		if d.Model != nil {
			drive.Model = strings.TrimSpace(*d.Model)
		}
		switch rota := strings.Trim(string(d.Rota), `"`); {
		case d.Tran != nil && *d.Tran == "nvme":
			drive.Type = "nvme"
		case rota == "true" || rota == "1":
			drive.Type = "hdd"
		}
		found = append(found, drive)
	}
	if len(found) == 0 {
		return nil, errors.New("no drives in lsblk's output")
	}
	sort.Slice(found, func(i, j int) bool { return found[i].ID < found[j].ID })
	return found, nil
}

// diskLinks is the /dev/disk/by-id link each disk is named by: its first link that hardwareScript keeps
// other than wwn- and scsi-, else its first wwn- link, else its first scsi- link.
func diskLinks(byID string) map[string]string {
	rank := func(link string) int {
		switch {
		case strings.HasPrefix(link, "wwn-"):
			return 1
		case strings.HasPrefix(link, "scsi-"):
			return 2
		}
		return 0
	}
	ids := map[string]string{}
	for _, line := range strings.Split(byID, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		if id, ok := ids[f[1]]; !ok || rank(f[0]) < rank(id) {
			ids[f[1]] = f[0]
		}
	}
	return ids
}
