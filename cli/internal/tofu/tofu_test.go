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
	"github.com/a-h-i/autark8s/cli/internal/topology"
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

// newProject has the cluster c with its root, and the adopter's root dns, with a sops that answers each key with its name, or fails once broken exists.
func newProject(t *testing.T) (root, broken string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("findmnt is Linux's")
	}
	root, bin := t.TempDir(), t.TempDir()
	broken = filepath.Join(t.TempDir(), "broken")
	write(t, topology.ClusterFile(root, "c"), "name: c\n", 0o644)
	for _, r := range []string{"clusters/c", "dns"} {
		write(t, filepath.Join(root, "tofu", r, "state.sops.yaml"), "passphrase: ENC[x]\n", 0o644)
	}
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
	root, _ := newProject(t)
	r, err := Open(context.Background(), tool.For(root), "clusters/c")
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
	root, _ := newProject(t)
	write(t, filepath.Join(root, "tofu", "clusters", "c", "backend.sops.yaml"), "access_key_id: ENC[x]\n", 0o644)
	r, err := Open(context.Background(), tool.For(root), "clusters/c")
	if err != nil {
		t.Fatal(err)
	}
	if vars := variables(r); vars["AWS_ACCESS_KEY_ID"] != "stub-access_key_id" || vars["AWS_SECRET_ACCESS_KEY"] != "stub-secret_access_key" {
		t.Error("the bucket's credentials are not those of backend.sops.yaml")
	}
}

func TestARootOfNoClusterGetsItsEncryptionAndNothingOfACluster(t *testing.T) {
	root, _ := newProject(t)
	write(t, filepath.Join(root, "tofu", "clusters", "gone", "state.sops.yaml"), "passphrase: ENC[x]\n", 0o644)
	t.Setenv("XDG_RUNTIME_DIR", "")
	for _, name := range []string{"dns", "clusters/gone"} {
		r, err := Open(context.Background(), tool.For(root), name)
		if err != nil {
			t.Fatal(err)
		}
		if r, err = r.WithCertificate(context.Background()); err != nil {
			t.Fatal(err)
		}
		vars := variables(r)
		if !strings.Contains(vars["TF_ENCRYPTION"], `passphrase = "stub-passphrase"`) {
			t.Errorf("%s: TF_ENCRYPTION %s", name, vars["TF_ENCRYPTION"])
		}
		for _, variable := range []string{"TF_VAR_talos_client", "TF_VAR_build_dir"} {
			if _, set := vars[variable]; set {
				t.Errorf("%s: %s is set", name, variable)
			}
		}
	}
}

// answerWith makes sops print the passphrase.
func answerWith(t *testing.T, passphrase string) {
	t.Helper()
	bin := t.TempDir()
	write(t, filepath.Join(bin, "passphrase"), passphrase, 0o644)
	write(t, filepath.Join(bin, "sops"), "#!/bin/sh\ncat "+bin+"/passphrase\n", 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestAPassphraseCantChangeTheEncryptionsSettings(t *testing.T) {
	root, _ := newProject(t)
	answerWith(t, `a"b\c${d}%{e}`)
	r, err := Open(context.Background(), tool.For(root), "dns")
	if err != nil {
		t.Fatal(err)
	}
	if e := variables(r)["TF_ENCRYPTION"]; !strings.Contains(e, `passphrase = "a\"b\\c\u0024{d}\u0025{e}"`) {
		t.Errorf("TF_ENCRYPTION %s", e)
	}
}

func TestAPassphraseWithAControlCharacterIsRefusedAndNotRepeated(t *testing.T) {
	root, _ := newProject(t)
	for _, control := range []string{"\n", "\t", "\r", "\x01", "\x7f"} {
		answerWith(t, "made-up"+control+"words")
		_, err := Open(context.Background(), tool.For(root), "dns")
		if err == nil || !strings.Contains(err.Error(), "tofu/dns/state.sops.yaml holds a control character") || strings.Contains(err.Error(), "made-up") {
			t.Errorf("%q: got %v", control, err)
		}
	}
}

func TestOpenRefusesWhatIsNoRootOfTheProject(t *testing.T) {
	root, broken := newProject(t)
	outside := t.TempDir()
	for _, dir := range []string{outside, filepath.Join(root, "ansible"), filepath.Join(root, "tofu", "modules", "cluster")} {
		write(t, filepath.Join(dir, "state.sops.yaml"), "passphrase: ENC[x]\n", 0o644)
	}
	write(t, filepath.Join(root, "tofu", "bare", "main.tf"), "", 0o644)
	for link, target := range map[string]string{"away": outside, "linked": filepath.Join(root, "tofu", "modules", "cluster")} {
		if err := os.Symlink(target, filepath.Join(root, "tofu", link)); err != nil {
			t.Fatal(err)
		}
	}
	// A refusal comes before anything is decrypted.
	write(t, broken, "", 0o644)
	for name, says := range map[string]string{
		"../ansible":                       "not a folder under tofu/",
		"dns/../../ansible":                "not a folder under tofu/",
		filepath.Join(root, "tofu", "dns"): "not a folder under tofu/",
		".":                                "not a folder under tofu/",
		"":                                 "not a folder under tofu/",
		"away":                             "not a folder under tofu/",
		"modules":                          "holds modules, not roots",
		"modules/cluster":                  "holds modules, not roots",
		"dns/../modules/cluster":           "holds modules, not roots",
		"linked":                           "holds modules, not roots",
		"nowhere":                          "no root module: tofu/nowhere",
		"bare":                             "`autark8s-secret-skeleton tofu/bare/state.sops.yaml passphrase`",
	} {
		if _, err := Open(context.Background(), tool.For(root), name); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: got %v, want %q", name, err, says)
		}
	}
}

func TestOpenNamesTheFileItCantDecrypt(t *testing.T) {
	root, broken := newProject(t)
	write(t, broken, "", 0o644)
	if _, err := Open(context.Background(), tool.For(root), "clusters/c"); err == nil || !strings.Contains(err.Error(), "tofu/clusters/c/state.sops.yaml") {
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
