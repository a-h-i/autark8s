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

func TestInstallLocksADriverThatIsPinnedAndInstalledButNotLocked(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("mise.toml", "[tools.autark8s-dns-rfc2136]\nversion = \"0.2\"\n")
	write("mise.lock", "")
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
