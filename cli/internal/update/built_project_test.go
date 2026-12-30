// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// builtDir holds the projects newProject copies; TestMain removes it.
var builtDir struct {
	sync.Once
	path string
	err  error
}

// builtProject is one project of the run; root is empty until a build succeeds.
type builtProject struct {
	sync.Mutex
	root string
}

var builtProjects sync.Map

// newProject returns the test's own copy of the project buildProject makes, which is built once per run.
func newProject(t *testing.T, tools string, clusters ...string) string {
	t.Helper()
	root := t.TempDir()
	// cp -a keeps modes, links and times.
	if out, err := exec.Command("cp", "-a", sharedProject(t, tools, clusters)+"/.", root).CombinedOutput(); err != nil {
		t.Fatalf("copy the project: %v\n%s", err, out)
	}
	return root
}

func sharedProject(t *testing.T, tools string, clusters []string) string {
	t.Helper()
	value, _ := builtProjects.LoadOrStore(fmt.Sprintf("%q %q", tools, clusters), &builtProject{})
	p := value.(*builtProject)
	p.Lock()
	defer p.Unlock()
	if p.root != "" {
		return p.root
	}
	builtDir.Do(func() { builtDir.path, builtDir.err = os.MkdirTemp("", "update-projects-") })
	if builtDir.err != nil {
		t.Fatal(builtDir.err)
	}
	dir, err := os.MkdirTemp(builtDir.path, "")
	if err != nil {
		t.Fatal(err)
	}
	// The root has the mode of any new folder, not MkdirTemp's.
	root := filepath.Join(dir, "project")
	if err := os.Mkdir(root, 0o777); err != nil {
		t.Fatal(err)
	}
	buildProject(t, root, tools, clusters...)
	p.root = root
	return root
}
