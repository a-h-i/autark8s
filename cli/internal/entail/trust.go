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

	// trustNamespace is trust-manager's namespace, where the bundle's sources are.
	trustNamespace = "trust-manager"
	// rootsName is the ConfigMap of the project's roots, and rootsKey its key.
	rootsName, rootsKey = "project-roots", "roots.pem"
)

// callers is the Component of the patches that point callers at the bundle, as the layer's kustomization lists it.
func callers(layer string) kustomization.Entry {
	return kustomization.Entry{
		List:    "components",
		Value:   "../../autark8s/controllers/trust-roots/callers",
		Comment: "Points the " + layer + " at the trusted roots' bundle while autark8s.yaml names a root, written by `autark8s cluster sync`.",
	}
}

// rootsConfigMap holds the project's roots for the bundle; Flux substitutes nothing in it.
func rootsConfigMap(roots []byte) any {
	return configMap{"v1", "ConfigMap", metadata{
		Name:        rootsName,
		Namespace:   trustNamespace,
		Annotations: map[string]string{"kustomize.toolkit.fluxcd.io/substitute": "disabled"},
	}, map[string]string{rootsKey: string(roots)}}
}

// compareCallers lists the callers in the kustomization of the cluster folder's layer, if it exists, while there are roots, and takes them out when not.
func (p *Plan) compareCallers(folder, layer string, roots bool) error {
	file := path.Join(folder, layer, "kustomization.yaml")
	e := callers(layer)
	listed, err := kustomization.Has(filepath.Join(p.root, file), []kustomization.Entry{e})
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case roots && !listed:
		p.edit(file, addEntries(e))
	case !roots && listed:
		p.edit(file, func(file string) error { return kustomization.Remove(file, e) })
	}
	return nil
}

// trustRootsAction is Create when the generated kustomization at file gains the trusted roots' part, Remove when it loses it.
func trustRootsAction(file string, roots bool) (Action, error) {
	had, err := lists(file, "resources", trustRoots)
	switch {
	case err != nil:
		return "", err
	case roots && !had:
		return Create, nil
	case !roots && had:
		return Remove, nil
	}
	return "", nil
}
