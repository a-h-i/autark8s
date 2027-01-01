// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// pinnedProject is a project whose mise.toml pins the driver and whose mise.lock is empty.
func pinnedProject(t *testing.T, name, version string) string {
	t.Helper()
	root := t.TempDir()
	for file, text := range map[string]string{"mise.toml": "[tools." + name + "]\nversion = \"" + version + "\"\n", "mise.lock": ""} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestInstallLocksADriverThatIsPinnedAndInstalledButNotLocked(t *testing.T) {
	root := pinnedProject(t, "autark8s-dns-rfc2136", "0.2")
	// As mise does: a locked install of an installed tool fails while mise.lock lacks it.
	tooltest.Stub(t, "mise", `case "$1" in
-C) printf '{"PATH":"%s"}' "$PATH" ;;
which) echo /installs/"$2" ;;
lock) printf '[[tools.%s]]\n' "$2" >>mise.lock ;;
install) grep -qF "[[tools.$3]]" mise.lock ;;
esac`)
	installed, err := dns.Install(t.Context(), tooltest.Env(t, root), "rfc2136", func() {})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(installed.Files["mise.lock"]), "[[tools.autark8s-dns-rfc2136]]") {
		t.Errorf("the lock does not get the driver: %q", installed.Files)
	}
}

func TestInstallLeavesADriverOfOnesOwnThatMiseCannotLock(t *testing.T) {
	root := pinnedProject(t, "autark8s-dns-acme", "path:/opt/acme")
	// As mise does for a tool pinned by path: it finds it, and neither locks it nor installs it locked.
	tooltest.Stub(t, "mise", `case "$1" in
-C) printf '{"PATH":"%s"}' "$PATH" ;;
which) echo /opt/acme/"$2" ;;
*) echo "No lockfile URL found" >&2; exit 1 ;;
esac`)
	installed, err := dns.Install(t.Context(), tooltest.Env(t, root), "acme", func() {})
	if err != nil {
		t.Fatal(err)
	}
	if len(installed.Files) != 0 {
		t.Errorf("it changes %q", installed.Files)
	}
}
