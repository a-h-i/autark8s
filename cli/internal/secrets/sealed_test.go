// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package secrets

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestSealedRefusesAValueThatTheRuleLeavesReadable(t *testing.T) {
	_, recipient := newKey(t)
	for rule, refused := range map[string]bool{
		"": false,
		"    encrypted_regex: ^(data|stringData)$\n": false,
		"    encrypted_regex: ^token$\n":             true,
		"    unencrypted_regex: ^stringData$\n":      true,
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, sopsConfig), "creation_rules:\n  - age: "+recipient+"\n"+rule)
		for _, value := range []string{sentinel, "ENC[" + sentinel + "]"} {
			document := map[string]any{"stringData": map[string]string{"token": "x", "key_id": value}}
			out, err := Sealed(t.Context(), tooltest.Env(t, root), "a.sops.yaml", document,
				Field{Key: []string{"stringData", "token"}, Value: "x"}, Field{Key: []string{"stringData", "key_id"}, Value: value})
			if refused {
				if err == nil || !strings.Contains(err.Error(), "would hold stringData.key_id in clear") && !strings.Contains(err.Error(), "would hold stringData.token in clear") {
					t.Errorf("%q: got %v", rule, err)
				}
			} else if err != nil {
				t.Errorf("%q: %v", rule, err)
			}
			if err != nil && strings.Contains(err.Error(), sentinel) || err == nil && strings.Contains(string(out), sentinel) {
				t.Errorf("%q: the value is readable", rule)
			}
		}
	}
}

func TestSealedRefusesAFileThatDoesNotHoldAValueEncryptedAtItsPlace(t *testing.T) {
	field := Field{Key: []string{"stringData", "token"}, Value: "ENC[given]"}
	for name, tc := range map[string]struct{ text, err string }{
		"encrypted":                {"stringData:\n  token: ENC[other]", ""},
		"the value that was given": {"stringData:\n  token: ENC[given]", "would hold stringData.token in clear"},
		"gone":                     {"stringData:\n  other: ENC[other]", "would not hold stringData.token"},
		"elsewhere":                {"token: ENC[other]", "would not hold stringData.token"},
		"not text":                 {"stringData:\n  token: 1", "would hold stringData.token in clear"},
	} {
		t.Run(name, func(t *testing.T) {
			tooltest.Stub(t, "sops", "cat >/dev/null; echo '"+tc.text+"'")
			_, err := Sealed(t.Context(), tooltest.Env(t, t.TempDir()), "a.sops.yaml", map[string]string{}, field)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Errorf("got %v, want %q", err, tc.err)
			}
		})
	}
}

func TestSealedSaysNothingThatSopsSaid(t *testing.T) {
	root := t.TempDir()
	tooltest.Stub(t, "sops", "cat >&2; exit 3")
	_, err := Sealed(t.Context(), tooltest.Env(t, root), "a.sops.yaml", map[string]string{"token": sentinel}, Field{Key: []string{"token"}, Value: sentinel})
	if err == nil || !strings.Contains(err.Error(), "sops failed with exit status 3") || strings.Contains(err.Error(), sentinel) {
		t.Fatal("the error is not sops's exit status alone")
	}
	tooltest.Stub(t, "sops", "cat >&2; echo no matching creation rules found >&2; exit 1")
	_, err = Sealed(t.Context(), tooltest.Env(t, root), "a.sops.yaml", map[string]string{"token": sentinel}, Field{Key: []string{"token"}, Value: sentinel})
	if err == nil || !strings.Contains(err.Error(), "no rule in .sops.yaml matches the file") || strings.Contains(err.Error(), sentinel) {
		t.Fatal("the error is not that no rule matches")
	}
}
