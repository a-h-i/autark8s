// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package qemu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// programsInstalled are the paths distributions install QEMU at, the usual one first; the first one found runs.
var programsInstalled = []string{"qemu-system-x86_64", "/usr/libexec/qemu-kvm"}

// Program is the path of the QEMU that runs the VMs.
func Program() (string, error) {
	for _, program := range programsInstalled {
		if path, err := exec.LookPath(program); err == nil {
			return path, nil
		}
	}
	return "", fail(protocol.CodeUnsupported, "QEMU is not installed: neither %s is there (install the package qemu-system-x86, or qemu-kvm)", strings.Join(programsInstalled, " on the PATH nor "))
}

// DriveTypes lists the drives the installed QEMU can make.
func DriveTypes(ctx context.Context) ([]protocol.DriveType, error) {
	qemu, err := Program()
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, qemu, "-device", "help").Output()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return nil, fail(protocol.CodeInternal, "%s -device help: %v: %s", qemu, err, strings.TrimSpace(string(exit.Stderr)))
	case err != nil:
		return nil, fail(protocol.CodeInternal, "%s -device help: %v", qemu, err)
	}
	has := func(device string) bool { return bytes.Contains(out, []byte(`name "`+device+`",`)) }
	var types []protocol.DriveType
	if has("nvme") {
		types = append(types, protocol.DriveNVMe)
	}
	if has("ide-hd") && has("ich9-ahci") {
		types = append(types, protocol.DriveSSD, protocol.DriveHDD)
	}
	return types, nil
}

func fail(code protocol.ErrorCode, format string, args ...any) *protocol.Error {
	return &protocol.Error{Code: code, Message: fmt.Sprintf(format, args...), Source: protocol.SourceEngine}
}
