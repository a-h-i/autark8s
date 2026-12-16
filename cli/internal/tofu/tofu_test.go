// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// project has the cluster c's root, with a sops that answers each key with its name, or fails once broken exists.
func project(t *testing.T) (root, broken string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("findmnt is Linux's")
	}
	root, bin := t.TempDir(), t.TempDir()
	broken = filepath.Join(t.TempDir(), "broken")
	write(t, filepath.Join(root, "tofu", "clusters", "c", "state.sops.yaml"), "passphrase: ENC[x]\n", 0o644)
	write(t, filepath.Join(bin, "findmnt"), "#!/bin/sh\necho tmpfs\n", 0o755)
	write(t, filepath.Join(bin, "sops"), "#!/bin/sh\n[ ! -e "+broken+" ] || { echo 'no key' >&2; exit 1; }\nprintf 'stub-%s' \"$3\" | tr -d '[]\"'\n", 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	return root, broken
}

func variables(r Root) map[string]string {
	vars := map[string]string{}
	for _, kv := range r.Command(context.Background(), "plan").Env {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	return vars
}

func TestStateAndPlansAreEncryptedWithTheRootsPassphrase(t *testing.T) {
	root, _ := project(t)
	r, err := Open(context.Background(), tool.For(root), "c")
	if err != nil {
		t.Fatal(err)
	}
	vars := variables(r)
	if e := vars["TF_ENCRYPTION"]; !strings.Contains(e, `passphrase = "stub-passphrase"`) || strings.Count(e, "enforced = true") != 2 {
		t.Errorf("TF_ENCRYPTION %s", e)
	}
	if want := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "autark8s", "c", "build"); vars["TF_VAR_build_dir"] != want {
		t.Errorf("build folder %s, want %s", vars["TF_VAR_build_dir"], want)
	}
	if vars["AWS_ACCESS_KEY_ID"] != "" || vars["TF_VAR_talos_client"] != "" {
		t.Error("credentials the root does not need are set")
	}
}

func TestTheBucketsCredentialsComeFromTheRoot(t *testing.T) {
	root, _ := project(t)
	write(t, filepath.Join(root, "tofu", "clusters", "c", "backend.sops.yaml"), "access_key_id: ENC[x]\n", 0o644)
	r, err := Open(context.Background(), tool.For(root), "c")
	if err != nil {
		t.Fatal(err)
	}
	if vars := variables(r); vars["AWS_ACCESS_KEY_ID"] != "stub-access_key_id" || vars["AWS_SECRET_ACCESS_KEY"] != "stub-secret_access_key" {
		t.Error("the bucket's credentials are not those of backend.sops.yaml")
	}
}

func TestOpenNamesTheMissingRootAndTheFileItCantDecrypt(t *testing.T) {
	root, broken := project(t)
	if _, err := Open(context.Background(), tool.For(root), "nowhere"); err == nil || err.Error() != "no root module for nowhere: tofu/clusters/nowhere" {
		t.Errorf("got %v", err)
	}
	write(t, broken, "", 0o644)
	if _, err := Open(context.Background(), tool.For(root), "c"); err == nil || !strings.Contains(err.Error(), "tofu/clusters/c/state.sops.yaml") {
		t.Errorf("got %v", err)
	}
}

func TestOnlyCommandsThatReadTheConfigurationNeedACertificate(t *testing.T) {
	for command, want := range map[string]bool{"plan": true, "apply": true, "import": true, "destroy": true, "init": false, "state": false, "output": false} {
		if NeedsCertificate(command) != want {
			t.Errorf("%s: want %v", command, want)
		}
	}
}
