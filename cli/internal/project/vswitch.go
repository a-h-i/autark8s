// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"text/template"

	"gopkg.in/yaml.v3"
)

//go:embed vswitch.yaml.tmpl
var vswitchStarter string

var vswitchTemplate = template.Must(template.New("vswitch").Parse(vswitchStarter))

// The VLAN IDs the vSwitch schema allows.
const (
	minVLAN = 4000
	maxVLAN = 4091
)

// VSwitch is what a vSwitch's starter topology file is written from.
type VSwitch struct {
	Name     string
	VLAN     int // 0 takes the lowest VLAN no vSwitch has.
	Clusters []string
}

func (v VSwitch) validate() error {
	switch {
	case !namePattern.MatchString(v.Name):
		return fmt.Errorf("name %q: lower-case letters, digits and dashes, starting with a letter", v.Name)
	case v.VLAN != 0 && (v.VLAN < minVLAN || v.VLAN > maxVLAN):
		return fmt.Errorf("vlan %d: must be %d to %d", v.VLAN, minVLAN, maxVLAN)
	}
	for i, c := range v.Clusters {
		if !namePattern.MatchString(c) {
			return fmt.Errorf("cluster %q is not a cluster's name", c)
		}
		if slices.Contains(v.Clusters[:i], c) {
			return fmt.Errorf("cluster %s is named twice", c)
		}
	}
	return nil
}

// AddVSwitch writes the vSwitch's starter topology file into the project at root: its VLAN and the
// clusters on it, with no public addresses. It never overwrites a file.
func AddVSwitch(root string, v VSwitch) (string, error) {
	if err := v.validate(); err != nil {
		return "", err
	}
	for _, c := range v.Clusters {
		path := filepath.Join(root, "topology", "clusters", c+".yaml")
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("the project has no cluster %s (%s)", c, path)
		} else if err != nil {
			return "", err
		}
	}
	others, err := vswitches(root)
	if err != nil {
		return "", err
	}
	vlans := map[int]string{}
	for _, other := range others {
		vlans[other.VLAN] = other.Name
		for _, c := range v.Clusters {
			if _, on := other.Clusters[c]; on {
				return "", fmt.Errorf("cluster %s is on vSwitch %s already", c, other.Name)
			}
		}
	}
	if v.VLAN == 0 {
		for vlan := minVLAN; vlan <= maxVLAN && v.VLAN == 0; vlan++ {
			if _, taken := vlans[vlan]; !taken {
				v.VLAN = vlan
			}
		}
		if v.VLAN == 0 {
			return "", fmt.Errorf("every VLAN from %d to %d is taken", minVLAN, maxVLAN)
		}
	} else if other, taken := vlans[v.VLAN]; taken {
		return "", fmt.Errorf("vlan %d is vSwitch %s's", v.VLAN, other)
	}
	var out bytes.Buffer
	if err := vswitchTemplate.Execute(&out, v); err != nil {
		return "", err
	}
	path := filepath.Join(root, "topology", "vswitches", v.Name+".yaml")
	return path, writeNew(path, out.Bytes())
}

// vswitchFile is the part of a vSwitch's topology file the commands read.
type vswitchFile struct {
	Name     string               `yaml:"name"`
	VLAN     int                  `yaml:"vlan"`
	Clusters map[string]yaml.Node `yaml:"clusters"`
}

// vswitches returns the project's vSwitch files.
func vswitches(root string) ([]vswitchFile, error) {
	paths, err := filepath.Glob(filepath.Join(root, "topology", "vswitches", "*.yaml"))
	if err != nil {
		return nil, err
	}
	files := make([]vswitchFile, 0, len(paths))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var file vswitchFile
		if err := yaml.Unmarshal(raw, &file); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		files = append(files, file)
	}
	return files, nil
}
