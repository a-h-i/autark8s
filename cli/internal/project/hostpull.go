// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// HostFile is the path of the host file of host name in the project at root, and the address it gives.
func HostFile(root, name string) (path, address string, err error) {
	if !namePattern.MatchString(name) {
		return "", "", fmt.Errorf("name %q: lower-case letters, digits and dashes, starting with a letter", name)
	}
	path = topology.HostFile(root, name)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("no host file named %s: %s", name, path)
	}
	if err != nil {
		return "", "", err
	}
	var host struct{ Address string }
	if err := yaml.Unmarshal(raw, &host); err != nil {
		return "", "", fmt.Errorf("%s: %w", path, err)
	}
	if err := checkIPv4(host.Address); err != nil {
		return "", "", fmt.Errorf("%s: %w", path, err)
	}
	return path, host.Address, nil
}

// ReplaceHardware replaces the hardware block of the host file at path with hw and keeps every other line.
// It returns the lines that changed, as `- ` for the file's and `+ ` for the new, and writes nothing when none did.
func ReplaceHardware(path string, hw Hardware) ([]string, error) {
	if err := hw.validate(); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var block bytes.Buffer
	if err := hostTemplate.ExecuteTemplate(&block, "hardware", hw); err != nil {
		return nil, err
	}
	start, end, err := hardwareSpan(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	changes := lineChanges(strings.SplitAfter(string(raw[start:end]), "\n"), strings.SplitAfter(block.String(), "\n"))
	if len(changes) == 0 {
		return nil, nil
	}
	out := append(append(append([]byte(nil), raw[:start]...), block.Bytes()...), raw[end:]...)
	written, err := hardwareOf(out)
	if err != nil {
		return nil, fmt.Errorf("%s: the file with the new hardware block does not read back: %w", path, err)
	}
	hw.CPUs = nil
	if !reflect.DeepEqual(written, hw) {
		return nil, fmt.Errorf("%s: the file with the new hardware block reads back as %+v, not %+v; nothing was written", path, written, hw)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	return changes, os.WriteFile(path, out, info.Mode().Perm())
}

// hardwareSpan is the byte range of the top-level hardware key in raw, from its line's start to the end
// of the line of its last value, line end included.
func hardwareSpan(raw []byte) (start, end int, err error) {
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return 0, 0, err
	}
	if len(docs) == 0 || len(docs[0].Content) == 0 || yamledit.Key(docs[0].Content[0], "hardware") == nil {
		return 0, 0, errors.New("no hardware block")
	}
	top := docs[0].Content[0]
	end, _, err = yamledit.EndOfMapping(raw, yamledit.Get(top, "hardware"))
	if err != nil {
		return 0, 0, fmt.Errorf("the hardware block: %w", err)
	}
	if end < len(raw) {
		end++
	}
	return offsetOfLine(raw, yamledit.Key(top, "hardware").Line), end, nil
}

// offsetOfLine is the byte offset in raw of the start of line n, counted from 1.
func offsetOfLine(raw []byte, n int) int {
	offset := 0
	for ; n > 1; n-- {
		offset += bytes.IndexByte(raw[offset:], '\n') + 1
	}
	return offset
}

// hardwareOf is the hardware block of the host file raw.
func hardwareOf(raw []byte) (Hardware, error) {
	var file struct {
		Hardware struct {
			MemoryMiB int `yaml:"memory_mib"`
			Uplink    struct{ MAC string }
			Drives    []struct {
				ID          string
				CapacityGiB int `yaml:"capacity_gib"`
				Type, Model string
			}
		}
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return Hardware{}, err
	}
	hw := Hardware{MemoryMiB: file.Hardware.MemoryMiB, UplinkMAC: file.Hardware.Uplink.MAC}
	for _, d := range file.Hardware.Drives {
		hw.Drives = append(hw.Drives, Drive{ID: d.ID, CapacityGiB: d.CapacityGiB, Type: d.Type, Model: d.Model})
	}
	return hw, nil
}

// lineChanges is the shortest edit from a to b, as `- ` and `+ ` lines without their line ends.
func lineChanges(a, b []string) []string {
	a, b = nonEmpty(a), nonEmpty(b)
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var changes []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || common[i][j+1] >= common[i+1][j]):
			changes = append(changes, "+ "+b[j])
			j++
		default:
			changes = append(changes, "- "+a[i])
			i++
		}
	}
	return changes
}

func nonEmpty(lines []string) []string {
	var kept []string
	for _, l := range lines {
		if l = strings.TrimRight(l, "\n"); strings.TrimSpace(l) != "" {
			kept = append(kept, l)
		}
	}
	return kept
}
