// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"errors"
	"os"
	"path"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
)

const (
	rootsFile  = "trust-roots.yaml"
	trustRoots = "../../../autark8s/controllers/trust-roots"

	// TrustNamespace is trust-manager's namespace, where the bundle's sources are.
	TrustNamespace = "trust-manager"
	// RootsConfigMap is the ConfigMap of the project's roots, and RootsKey its key.
	RootsConfigMap, RootsKey = "project-roots", "roots.pem"
)

// callers is the Component of the patches that point callers at the bundle, as a layer of the cluster lists it.
var callers = kustomization.Entry{
	List:    "components",
	Value:   "../../autark8s/controllers/trust-roots/callers",
	Comment: "Points the apps at the trusted roots' bundle while autark8s.yaml names a root, written by `autark8s cluster sync`.",
}

// rootsConfigMap holds the project's roots for the bundle; Flux substitutes nothing in it.
func rootsConfigMap(roots []byte) any {
	return configMap{"v1", "ConfigMap", metadata{
		Name:        RootsConfigMap,
		Namespace:   TrustNamespace,
		Annotations: map[string]string{"kustomize.toolkit.fluxcd.io/substitute": "disabled"},
	}, map[string]string{RootsKey: string(roots)}}
}

// compareCallers adds the change that lists the callers in the apps layer while there are roots, and takes them out
// when there are none. A cluster without an apps layer is left alone.
func (p *Plan) compareCallers(apps string, roots bool) error {
	file := filepath.Join(p.root, apps)
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	listed, err := lists(file, callers.List, path.Clean(callers.Value))
	switch {
	case err != nil:
		return err
	case roots && !listed:
		p.Changes = append(p.Changes, Change{Path: apps, Action: Update, edit: addEntry(callers)})
	case !roots && listed:
		p.Changes = append(p.Changes, Change{Path: apps, Action: Update, edit: func(file string) error {
			return kustomization.Remove(file, callers)
		}})
	}
	return nil
}
