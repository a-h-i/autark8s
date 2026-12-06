// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"text/template"
)

// SOPSFile is the name of the file that says who can decrypt what.
const SOPSFile = ".sops.yaml"

//go:embed sops.yaml.tmpl
var sopsTemplate string

type recipient struct{ Name, Key string }

// sopsConfig returns the SOPS configuration the project file of the project at root gives: a rule
// per cluster that has an age key, and one for what only admins read.
func sopsConfig(root string) ([]byte, error) {
	have, err := ReadSettings(root)
	if err != nil {
		return nil, err
	}
	var admins, clusters []recipient
	for name, a := range have.Admins {
		if a.AgeKey != "" {
			admins = append(admins, recipient{name, a.AgeKey})
		}
	}
	if len(admins) == 0 {
		return nil, fmt.Errorf("no admin has an age key in %s: add one with `autark8s admin add:age`", File)
	}
	for name, c := range have.Clusters {
		if c.AgeKey != "" {
			clusters = append(clusters, recipient{name, c.AgeKey})
		}
	}
	sort.Slice(admins, func(i, j int) bool { return admins[i].Name < admins[j].Name })
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].Name < clusters[j].Name })
	var out bytes.Buffer
	err = template.Must(template.New(SOPSFile).Parse(sopsTemplate)).Execute(&out, struct{ Admins, Clusters []recipient }{admins, clusters})
	return out.Bytes(), err
}

// RenderSOPS writes the SOPS configuration of the project at root from its project file, and says
// whether the file changed.
func RenderSOPS(root string) (bool, error) {
	want, err := sopsConfig(root)
	if err != nil {
		return false, err
	}
	path := filepath.Join(root, SOPSFile)
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
		return false, nil
	}
	return true, os.WriteFile(path, want, 0o644)
}

// SOPSIsCurrent says whether the SOPS configuration of the project at root is what its project file gives.
func SOPSIsCurrent(root string) (bool, error) {
	want, err := sopsConfig(root)
	if err != nil {
		return false, err
	}
	have, err := os.ReadFile(filepath.Join(root, SOPSFile))
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return bytes.Equal(have, want), nil
}
