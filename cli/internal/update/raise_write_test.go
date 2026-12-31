// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestAnEditThatWouldBreakTheFileIsNotWritten(t *testing.T) {
	t.Parallel()
	const before = "a: 1\n"
	path := filepath.Join(t.TempDir(), "list.yml")
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	breaks := inYAML(func([]byte, []*yaml.Node) []finding {
		return []finding{{what: "a", raised: "2", edits: []textEdit{{3, 4, "[2"}}}}
	})

	wrote, err := raiseVersions{&state{}}.raise(Env{Root: filepath.Dir(path), Out: &out}, "list.yml", breaks)

	if wrote || err != nil {
		t.Errorf("wrote %v, error %v", wrote, err)
	}
	if got, _ := os.ReadFile(path); string(got) != before {
		t.Errorf("the file became %q", got)
	}
	if want := "left the versions in list.yml as it is: update can't change it and keep it readable; raise a to 2 yourself\n"; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}
