// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package qemu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// The stubs print lines of what QEMU 11.1, and a qemu-kvm 10.1 built without NVMe, print of their devices, and one that has
// IDE disks without the AHCI controller.
func TestDriveTypesAreThoseTheFirstQEMUInstalledMakes(t *testing.T) {
	dir := t.TempDir()
	full, trimmed, none, missing := filepath.Join(dir, "full"), filepath.Join(dir, "trimmed"), filepath.Join(dir, "none"), filepath.Join(dir, "missing")
	noAHCI := filepath.Join(dir, "no-ahci")
	sata := `name "ich9-ahci", bus PCI, alias "ahci"` + "\n" + `name "ide-hd", bus IDE, desc "virtual IDE disk"`
	for path, devices := range map[string]string{
		full:    `name "nvme", bus PCI, desc "Non-Volatile Memory Express"` + "\n" + `name "nvme-ns", bus nvme-bus, desc "Virtual NVMe namespace"` + "\n" + sata,
		trimmed: `name "nvme-ns", bus nvme-bus` + "\n" + sata,
		none:    `name "virtio-blk-pci", bus PCI, alias "virtio-blk"`,
		noAHCI:  `name "ide-hd", bus IDE, desc "virtual IDE disk"`,
	} {
		script := "#!/bin/sh\n[ \"$*\" = '-device help' ] || exit 1\ncat <<'END'\n" + devices + "\nEND\n"
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	installed := programsInstalled
	t.Cleanup(func() { programsInstalled = installed })
	for _, c := range []struct {
		programs []string
		types    []protocol.DriveType
	}{
		{[]string{full, trimmed}, []protocol.DriveType{protocol.DriveNVMe, protocol.DriveSSD, protocol.DriveHDD}},
		{[]string{missing, trimmed}, []protocol.DriveType{protocol.DriveSSD, protocol.DriveHDD}},
		{[]string{none}, nil},
		{[]string{noAHCI}, nil},
	} {
		programsInstalled = c.programs
		if types, err := DriveTypes(context.Background()); err != nil || !slices.Equal(types, c.types) {
			t.Fatalf("%v: %v, %v", c.programs, types, err)
		}
	}
	programsInstalled = []string{missing}
	var refused *protocol.Error
	if _, err := DriveTypes(context.Background()); !errors.As(err, &refused) || refused.Code != protocol.CodeUnsupported {
		t.Fatalf("with no QEMU: %v", err)
	}
	broken := filepath.Join(dir, "broken")
	if err := os.WriteFile(broken, []byte("#!/bin/sh\necho 'qemu-kvm: cannot open the module directory' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	programsInstalled = []string{broken}
	if _, err := DriveTypes(context.Background()); !errors.As(err, &refused) || !strings.Contains(refused.Message, "cannot open the module directory") {
		t.Fatalf("with a QEMU that fails: %v", err)
	}
}
