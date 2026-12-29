// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// secretProject is a project with the cluster ci whose .sops.yaml encrypts under kubernetes/ci/ and tofu/ to an age key made here.
func secretProject(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("sops"); err != nil {
		t.Skip("sops is not installed")
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, SOPSFile), "creation_rules:\n"+
		"  - path_regex: kubernetes/ci/.*\\.sops\\.ya?ml$\n    encrypted_regex: ^(data|stringData)$\n    age: "+testAge("s")+"\n"+
		"  - path_regex: tofu/.*\\.sops\\.ya?ml$\n    age: "+testAge("s")+"\n")
	writeTestFile(t, filepath.Join(root, "topology", "clusters", "ci.yaml"), "name: ci\n")
	return root
}

func writeTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readYAML(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestANewKubernetesSecretHasEmptyValuesReadableMetadataAndSOPSsIntegrityCheck(t *testing.T) {
	root := secretProject(t)
	file, err := NewSecret{Rel: "kubernetes/ci/apps/my-app/db.sops.yaml", Keys: []string{"user", "password"}, Secret: "my-app/db"}.Write(context.Background(), envOf(t, root))
	if err != nil {
		t.Fatal(err)
	}
	doc := readYAML(t, file)
	metadata, _ := doc["metadata"].(map[string]any)
	if doc["kind"] != "Secret" || doc["type"] != "Opaque" || metadata["namespace"] != "my-app" || metadata["name"] != "db" {
		t.Errorf("%v", doc)
	}
	if data, _ := doc["stringData"].(map[string]any); len(data) != 2 || data["user"] != "" || data["password"] != "" {
		t.Errorf("stringData: %v", doc["stringData"])
	}
	if s, _ := doc["sops"].(map[string]any); s["mac"] == nil {
		t.Errorf("no MAC: %v", doc["sops"])
	}
	if raw, _ := os.ReadFile(file); strings.Index(string(raw), "user") > strings.Index(string(raw), "password") {
		t.Errorf("the keys are out of order:\n%s", raw)
	}

	// No message below holds a value or the file's text.
	file, err = NewSecret{Rel: "kubernetes/ci/apps/my-app/admin.sops.yaml", Keys: []string{"username"}, Generate: []string{"password"}, Secret: "my-app/admin"}.Write(context.Background(), envOf(t, root))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := readYAML(t, file)["stringData"].(map[string]any)
	if password, _ := data["password"].(string); !strings.HasPrefix(password, "ENC[") {
		t.Error("the generated password is not encrypted")
	}
	if len(data) != 2 || data["username"] != "" {
		t.Error("username is not left empty beside the generated password")
	}
}

func TestANewSecretsContentHasAValueOfItsOwnForEachGeneratedKeyAndNoneForTheOthers(t *testing.T) {
	document, err := NewSecret{Keys: []string{"username"}, Generate: []string{"password", "token"}}.document()
	if err != nil {
		t.Fatal(err)
	}
	var content map[string]any
	if err := document.Decode(&content); err != nil {
		t.Fatal("the content does not decode")
	}
	// No message here holds a value.
	if len(content) != 3 || content["username"] != "" {
		t.Errorf("%d keys, or username is not empty", len(content))
	}
	password, _ := content["password"].(string)
	token, _ := content["token"].(string)
	if len(password) != 64 || len(token) != 64 {
		t.Errorf("password has %d characters and token %d, want 64", len(password), len(token))
	}
	if password == token {
		t.Error("password and token are the same")
	}
}

func TestANewSecretsTypeIsSetAndOutsideKubernetesTheKeysSitAtTheTop(t *testing.T) {
	root := secretProject(t)
	env := envOf(t, root)
	file, err := NewSecret{Rel: "kubernetes/ci/apps/my-app/pull.sops.yaml", Keys: []string{".dockerconfigjson"}, Secret: "my-app/pull", Type: "kubernetes.io/dockerconfigjson"}.Write(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if doc := readYAML(t, file); doc["type"] != "kubernetes.io/dockerconfigjson" {
		t.Errorf("type: %v", doc["type"])
	}
	file, err = NewSecret{Rel: "tofu/clusters/ci/dns.sops.yaml", Keys: []string{"access_key"}}.Write(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if doc := readYAML(t, file); len(doc) != 2 || doc["sops"] == nil {
		t.Errorf("%v", doc)
	}
}

func TestANewSecretIsRefusedAndNothingWrittenWhere(t *testing.T) {
	root := secretProject(t)
	writeTestFile(t, filepath.Join(root, "tofu", "kept.sops.yaml"), "kept\n")
	for name, c := range map[string]struct {
		s    NewSecret
		says string
	}{
		"the file exists":                           {NewSecret{Rel: "tofu/kept.sops.yaml", Keys: []string{"a"}}, "exists; change it with: sops edit tofu/kept.sops.yaml"},
		"no cluster's key applies":                  {NewSecret{Rel: "kubernetes/apps/x.sops.yaml", Keys: []string{"a"}, Secret: "a/b"}, "no cluster's key applies"},
		"under kubernetes/ without a Secret":        {NewSecret{Rel: "kubernetes/ci/x.sops.yaml", Keys: []string{"a"}}, "--k8s-secret <namespace>/<name>"},
		"a Secret outside kubernetes/":              {NewSecret{Rel: "tofu/x.sops.yaml", Keys: []string{"a"}, Secret: "a/b"}, "--k8s-secret and --type are for files under kubernetes/"},
		"no rule matches":                           {NewSecret{Rel: "docs/x.sops.yaml", Keys: []string{"a"}}, "no rule in .sops.yaml matches docs/x.sops.yaml"},
		"a Secret that .. takes out of kubernetes/": {NewSecret{Rel: "kubernetes/ci/../../tofu/x.sops.yaml", Keys: []string{"a"}, Secret: "a/b"}, "--k8s-secret and --type are for files under kubernetes/"},
		"./ before kubernetes/ without a Secret":    {NewSecret{Rel: "./kubernetes/ci/x.sops.yaml", Keys: []string{"a"}}, "--k8s-secret <namespace>/<name>"},
		"a file in kubernetes/ itself":              {NewSecret{Rel: "kubernetes/x.sops.yaml", Keys: []string{"a"}, Secret: "a/b"}, "no cluster's key applies"},
		"a key given twice":                         {NewSecret{Rel: "tofu/x.sops.yaml", Keys: []string{"a", "b", "a"}}, "a is given twice"},
		"not a secrets file's name":                 {NewSecret{Rel: "tofu/x.yaml", Keys: []string{"a"}}, "must end in .sops.yaml"},
		"outside the project":                       {NewSecret{Rel: "../x.sops.yaml", Keys: []string{"a"}}, "relative to the project's root"},
		"a key that is no key":                      {NewSecret{Rel: "tofu/x.sops.yaml", Keys: []string{"a b"}}, "not a key name: a b"},
		"a key both left empty and generated":       {NewSecret{Rel: "tofu/x.sops.yaml", Keys: []string{"a"}, Generate: []string{"a"}}, "a is given twice"},
		"a generated key SOPS would leave readable": {NewSecret{Rel: "tofu/x.sops.yaml", Keys: []string{"a"}, Generate: []string{"password_unencrypted"}}, "tofu/x.sops.yaml: SOPS would leave password_unencrypted in plain text"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := c.s.Write(context.Background(), envOf(t, root)); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "tofu", "x.sops.yaml")); err == nil {
				t.Error("wrote tofu/x.sops.yaml")
				os.Remove(filepath.Join(root, "tofu", "x.sops.yaml"))
			}
			if _, err := os.Stat(filepath.Join(root, "docs")); err == nil {
				t.Error("wrote under docs/")
			}
			if raw, _ := os.ReadFile(filepath.Join(root, "tofu", "kept.sops.yaml")); string(raw) != "kept\n" {
				t.Error("replaced the file")
			}
			if left, _ := filepath.Glob(filepath.Join(root, "tofu", ".*")); len(left) > 0 {
				t.Errorf("left %v", left)
			}
		})
	}
}

func TestASopsFailureThatIsNoMissingRuleIsNotBlamedOnTheRules(t *testing.T) {
	root := secretProject(t)
	writeTestFile(t, filepath.Join(root, SOPSFile), "creation_rules:\n  - path_regex: tofu/.*\\.sops\\.ya?ml$\n    age: not-an-age-recipient\n")
	_, err := NewSecret{Rel: "tofu/x.sops.yaml", Keys: []string{"a"}}.Write(context.Background(), envOf(t, root))
	if err == nil || strings.Contains(err.Error(), "no rule in") {
		t.Errorf("%v", err)
	}
}

// The stand-ins write what they are given back transformed; no message here holds an error's text, which a fault would leave a value in.
func TestAFailureOfSopsWithAGeneratedKeySaysNothingSopsWrote(t *testing.T) {
	const want = "encrypt tofu/x.sops.yaml: sops: exit status 3; to see what SOPS says, run this with each --generate <key> given as a plain <key>: nothing is generated then, and if that run succeeds, remove the file it made before you run this again"
	escaped := regexp.MustCompile(`\\u00([0-9a-f]{2})`)
	decoded := func(text string) string {
		return escaped.ReplaceAllStringFunc(text, func(e string) string {
			c, _ := strconv.ParseUint(e[4:], 16, 8)
			return string(rune(c))
		})
	}
	for name, script := range map[string]string{
		"as it was":          `cat >&2`,
		"split over lines":   `fold -w 32 >&2`,
		"in unicode escapes": `od -An -v -tx1 | tr -s ' ' '\n' | sed '/^$/d;s/^/\\u00/' | tr -d '\n' >&2`,
		"no matching rule":   `cat >&2; echo no matching creation rules >&2`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := writeWithSops(t, script, NewSecret{Rel: "tofu/x.sops.yaml", Generate: []string{"password"}})
			if err == nil {
				t.Fatal("no error")
			}
			if regexp.MustCompile(`[0-9a-f]{64}`).MatchString(strings.ReplaceAll(decoded(err.Error()), "\n", "")) {
				t.Error("a generated value can be read out of the error")
			}
			if err.Error() != want {
				t.Error("the error is not the fixed one")
			}
		})
	}
}

func TestAFailureOfSopsWithNoGeneratedKeySaysWhatSopsSaid(t *testing.T) {
	_, err := writeWithSops(t, `echo why >&2`, NewSecret{Rel: "tofu/x.sops.yaml", Keys: []string{"a"}})
	if err == nil || err.Error() != "encrypt tofu/x.sops.yaml: sops: why" {
		t.Errorf("%v", err)
	}
}

// writeWithSops writes the secret in a new project where sops is script, which then fails with status 3.
func writeWithSops(t *testing.T, script string, s NewSecret) (string, error) {
	t.Helper()
	root := secretProject(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "sops"), []byte("#!/bin/sh\n"+script+"\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return s.Write(context.Background(), envOf(t, root))
}
