// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"gopkg.in/yaml.v3"
)

// setValue sets the value at the path of mappings in the project file, making the mappings it lacks.
func setValue(root string, path []string, value string) error {
	return editProject(root, func(file *yaml.Node) error { return setIn(file, path, value) })
}

// addSSH gives the admin an SSH key alone and says whether the project file changed.
func addSSH(t *testing.T, root, name, key string) (bool, error) {
	added, err := AddAdmin(context.Background(), envOf(t, root), name, AdminKeys{SSH: key})
	return added.SSHChanged, err
}

// addAge gives the admin an age key alone.
func addAge(t *testing.T, root, name, recipient string) (bool, SecretsSync, error) {
	added, err := AddAdmin(context.Background(), envOf(t, root), name, AdminKeys{Age: recipient})
	return added.AgeChanged, added.Secrets, err
}

// envOf is the environment of the project at root.
func envOf(t *testing.T, root string) tool.Env {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	return env
}
