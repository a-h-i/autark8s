// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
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
	lines := strings.SplitAfter(string(raw), "\n")
	start, end := hardwareLines(lines)
	if start < 0 {
		return nil, fmt.Errorf("%s has no hardware block", path)
	}
	changes := lineChanges(lines[start:end], strings.SplitAfter(block.String(), "\n"))
	if len(changes) == 0 {
		return nil, nil
	}
	out := strings.Join(lines[:start], "") + block.String() + strings.Join(lines[end:], "")
	return changes, os.WriteFile(path, []byte(out), 0o644)
}

// hardwareLines are the first and the end lines of the top-level hardware key: its line and every
// indented or blank line after it, but the blank lines at its end.
func hardwareLines(lines []string) (int, int) {
	for i, line := range lines {
		if !strings.HasPrefix(line, "hardware:") {
			continue
		}
		end := i + 1
		for j := i + 1; j < len(lines); j++ {
			l := lines[j]
			if strings.TrimSpace(l) == "" {
				continue
			}
			if l[0] != ' ' && l[0] != '\t' {
				break
			}
			end = j + 1
		}
		return i, end
	}
	return -1, -1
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
