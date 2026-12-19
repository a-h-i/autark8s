// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"errors"
	"os"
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

// callers is the Component of the patches that point callers at the bundle, as a layer of the cluster lists it.
var callers = kustomization.Entry{
	List:    "components",
	Value:   "../../autark8s/controllers/trust-roots/callers",
	Comment: "Points the apps at the trusted roots' bundle while autark8s.yaml names a root, written by `autark8s cluster sync`.",
}

// rootsConfigMap holds the project's roots for the bundle; Flux substitutes nothing in it.
func rootsConfigMap(roots []byte) any {
	return configMap{"v1", "ConfigMap", metadata{
		Name:        rootsName,
		Namespace:   trustNamespace,
		Annotations: map[string]string{"kustomize.toolkit.fluxcd.io/substitute": "disabled"},
	}, map[string]string{rootsKey: string(roots)}}
}

// compareCallers lists the callers in the apps layer at file, if it exists, while there are roots, and takes them out when not.
func (p *Plan) compareCallers(apps string, roots bool) error {
	file := filepath.Join(p.root, apps)
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	listed, err := kustomization.Has(file, []kustomization.Entry{callers})
	switch {
	case err != nil:
		return err
	case roots && !listed:
		p.Changes = append(p.Changes, Change{Path: apps, Action: Update, edit: addEntries(callers)})
	case !roots && listed:
		p.Changes = append(p.Changes, Change{Path: apps, Action: Update, edit: func(file string) error {
			return kustomization.Remove(file, callers)
		}})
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
