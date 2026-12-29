// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"errors"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// checkedFiles are the files whose names were checked, as they were read then.
type checkedFiles struct {
	clusters, destinations map[string][]byte
}

// readNamed reads a file as topology.ReadNamed does.
type readNamed func(topology.Kind, string) ([]byte, error)

// checkNames gives the first refusal of the names a removal knows: every name's grammar, before any file is read,
// then what each file says. The host comes first, then the clusters of the folder, then those of the choices and the destinations.
func checkNames(host string, clusters []string, choices []Choice, read readNamed) (checkedFiles, error) {
	none := checkedFiles{}
	named := slices.Clone(clusters)
	var destinations []string
	for _, c := range choices {
		named = append(named, c.Cluster)
		if c.To != "" {
			destinations = append(destinations, c.To)
		}
	}
	if err := topology.CheckName(topology.HostKind, host); err != nil {
		return none, err
	}
	for _, name := range named {
		if err := topology.CheckName(topology.ClusterKind, name); err != nil {
			return none, err
		}
	}
	for _, name := range destinations {
		if err := topology.CheckName(topology.HostKind, name); err != nil {
			return none, err
		}
	}
	if _, err := checkFile(read, topology.HostKind, host); err != nil {
		return none, err
	}
	checked := checkedFiles{clusters: map[string][]byte{}, destinations: map[string][]byte{}}
	for _, name := range clusters {
		raw, err := checkFile(read, topology.ClusterKind, name)
		if err != nil {
			return none, err
		}
		checked.clusters[name] = raw
	}
	for _, name := range destinations {
		raw, err := checkFile(read, topology.HostKind, name)
		if err != nil {
			return none, err
		}
		if raw != nil {
			checked.destinations[name] = raw
		}
	}
	return checked, nil
}

// checkFile gives the file's bytes, or nil for one that is missing or can't be read, which is left to whoever uses it.
func checkFile(read readNamed, kind topology.Kind, name string) ([]byte, error) {
	raw, err := read(kind, name)
	var refused *topology.NameError
	switch {
	case errors.As(err, &refused):
		return nil, refused
	case err != nil:
		return nil, nil
	}
	return raw, nil
}
