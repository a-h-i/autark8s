// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	_ "embed"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

//go:embed vswitch.yaml.tmpl
var vswitchStarter string

var vswitchTemplate = template.Must(template.New("vswitch").Funcs(template.FuncMap{"text": YAMLText}).Parse(vswitchStarter))

// VSwitch is what a vSwitch's starter topology file is written from.
type VSwitch struct {
	ID       int
	Subnets  []topology.Subnet
	Name     string
	VLAN     int // 0 takes the lowest VLAN no vSwitch has.
	Clusters []string
}

// VSwitchText is the vSwitch's starter topology file, with its clusters and no public addresses.
func VSwitchText(v VSwitch) ([]byte, error) {
	var out bytes.Buffer
	if err := vswitchTemplate.Execute(&out, v); err != nil {
		return nil, err
	}
	return out.Bytes(), checkSchema(topology.VSwitchFile("", v.Name), out.Bytes())
}

// WriteNew writes a file that must not exist yet.
func WriteNew(path string, content []byte) error { return writeNew(path, content) }
