// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// followsSchema says whether jv finds that a description follows server.schema.json, and what it printed.
func followsSchema(t *testing.T, file string) (bool, string) {
	t.Helper()
	out, err := exec.Command("jv", filepath.Join("..", "..", "server.schema.json"), file).CombinedOutput()
	if exit, ok := err.(*exec.ExitError); err != nil && (!ok || exit.ExitCode() != 1) {
		t.Fatalf("jv %s: %v: %s", file, err, out)
	}
	return err == nil, string(out)
}

func TestTheSchemaAndTheEngineAgreeOnEachDescription(t *testing.T) {
	if _, err := exec.LookPath("jv"); err != nil {
		t.Skip("jv is not installed")
	}
	for folder, good := range map[string]bool{
		"testdata/descriptions/good":    true,
		"testdata/descriptions/bad":     false,
		"../../cmd/autark8s-dev/offers": true,
	} {
		files, err := filepath.Glob(filepath.Join(folder, "*.json"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no %s descriptions: %v", folder, err)
		}
		for _, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if follows, out := followsSchema(t, file); follows != good {
				t.Errorf("%s: the schema's answer is %v: %s", file, follows, out)
			}
			if _, err := readDescription(raw); (err == nil) != good || (err != nil && code(err) != protocol.CodeInvalid) {
				t.Errorf("%s: the engine's answer is %v", file, err)
			}
		}
	}
}

func TestTheSchemaTakesEveryCPUOfTheTable(t *testing.T) {
	if _, err := exec.LookPath("jv"); err != nil {
		t.Skip("jv is not installed")
	}
	for _, m := range cpuModels {
		file := filepath.Join(t.TempDir(), "server.json")
		if err := os.WriteFile(file, described(m.Name, 4, protocol.Drive{Type: protocol.DriveSSD, CapacityGiB: 1}), 0o600); err != nil {
			t.Fatal(err)
		}
		if follows, out := followsSchema(t, file); !follows {
			t.Errorf("%s: %s", m.Name, out)
		}
	}
}

func TestARefusedDescriptionSaysWhatIsWrong(t *testing.T) {
	const drive = `{"type": "nvme", "capacity_gib": 20}`
	description := func(cpu, memory, drives string) string {
		return fmt.Sprintf(`{"cpu": %s, "memory_gib": %s, "drives": %s}`, cpu, memory, drives)
	}
	for says, raw := range map[string]string{
		`"Intel Core i9-13900" is not one the dev platform knows: Intel Core i5-9600K, Intel Core i7-6700`: description(`"Intel Core i9-13900"`, "4", "["+drive+"]"),
		"memory_gib is 4, 8, 16 or 32, not 6":            description(`"Intel Core i7-6700"`, "6", "["+drive+"]"),
		"/memory_gib is of the wrong kind":               description(`"Intel Core i7-6700"`, `"4"`, "["+drive+"]"),
		"/drives/1/serial is not a field":                description(`"Intel Core i7-6700"`, "4", "["+drive+`, {"type": "ssd", "serial": "S1"}]`),
		"drive 1: the type \"tape\" is not nvme":         description(`"Intel Core i7-6700"`, "4", "["+drive+`, {"type": "tape", "capacity_gib": 1}]`),
		"capacity_gib is a whole number from 1 to 65536": description(`"Intel Core i7-6700"`, "4", `[{"type": "ssd"}]`),
		"it is of the wrong kind":                        "[]",
		`duplicate object member name "cpu"`:             `{"cpu": "Intel Core i7-6700", "cpu": "Intel Core i7-8700"}`,
	} {
		if _, err := readDescription([]byte(raw)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, not %q", raw, err, says)
		}
	}
}
