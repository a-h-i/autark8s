// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// lockEntry is an entry of a lock file, with one hash made from word.
func lockEntry(address, version, word string) string {
	return "provider \"" + address + "\" {\n  version     = \"" + version + "\"\n  constraints = \"" + version + "\"\n  hashes = [\n    \"h1:" + word + "\",\n  ]\n}\n"
}

const (
	sopsAddress  = "registry.opentofu.org/carlpett/sops"
	talosAddress = "registry.opentofu.org/siderolabs/talos"
	ownAddress   = "registry.opentofu.org/hashicorp/random"

	moduleCall = "module \"cluster\" {\n  source = \"oci://ghcr.io/a-h-i/autark8s/tofu//cluster?digest=sha256:ab\"\n}\n"
	ownNeed    = "    random = {\n      source  = \"hashicorp/random\"\n      version = \"~> 3.0\" # ours\n    }\n"
)

// needs is a versions.tf with the two providers at the versions, and what the adopter added to required_providers.
func needs(sops, talos, own string) string {
	return "terraform {\n  # Our bucket.\n  backend \"s3\" {}\n\n  required_providers {\n" + own +
		"    talos = {\n      source  = \"siderolabs/talos\"\n      version = " + talos + "\n    }\n" +
		"    sops = {\n      version = " + sops + " # pinned\n      source  = \"carlpett/sops\"\n    }\n  }\n}\n"
}

// inCapitals is versions with the source of sops spelled another way.
func inCapitals(versions string) string {
	return strings.Replace(versions, "carlpett/sops", "Registry.OpenTofu.org/Carlpett/SOPS", 1)
}

// rootWith writes the files of the cluster ci and returns the project's root.
func rootWith(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "tofu", "clusters", "ci")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestMoveProvidersGivesARootTheVersionsOfTheWantedLock(t *testing.T) {
	const rel = "tofu/clusters/ci/"
	wanted := "# made by tofu init\n\n" + lockEntry(sopsAddress, "1.4.1", "newsops") + "\n" + lockEntry(talosAddress, "0.13.0", "newtalos")
	short := lockEntry(sopsAddress, "1.4.1", "short")
	ownLock := lockEntry(ownAddress, "3.1.0", "own")
	both := []string{"carlpett/sops 1.4.1", "siderolabs/talos 0.13.0"}
	talosOnly := []string{"siderolabs/talos 0.13.0"}
	current := needs(`"1.4.1"`, `"0.13.0"`, "")
	behind := needs(`"1.4.1"`, `"0.12.0"`, "")
	oldLock := short + "\n" + lockEntry(talosAddress, "0.12.0", "old")

	for name, c := range map[string]struct {
		files map[string]string
		want  ProviderMove
	}{
		"at the versions, with a short lock": {
			map[string]string{"main.tf": moduleCall, versionsFile: current, providerLock: short + "\n" + lockEntry(talosAddress, "0.13.0", "short")},
			ProviderMove{},
		},
		"one behind, beside a provider and comments of the adopter": {
			map[string]string{"main.tf": moduleCall, versionsFile: needs(`"1.4.1"`, `"0.12.0"`, ownNeed), providerLock: ownLock + "\n" + oldLock},
			ProviderMove{Behind: talosOnly, Files: []MovedFile{
				{rel + versionsFile, needs(`"1.4.1"`, `"0.13.0"`, ownNeed)},
				{rel + providerLock, ownLock + "\n" + short + "\n" + lockEntry(talosAddress, "0.13.0", "newtalos")},
			}},
		},
		"newer, and a range": {
			map[string]string{"main.tf": moduleCall, versionsFile: needs(`"~> 1.4"`, `"0.14.0"`, ""), providerLock: short + "\n" + lockEntry(talosAddress, "0.14.0", "newer")},
			ProviderMove{Behind: both, Files: []MovedFile{
				{rel + versionsFile, current},
				{rel + providerLock, short + "\n" + lockEntry(talosAddress, "0.13.0", "newtalos")},
			}},
		},
		"a source in capitals": {
			map[string]string{"main.tf": moduleCall, versionsFile: inCapitals(needs(`"1.4.0"`, `"0.13.0"`, "")), providerLock: lockEntry(sopsAddress, "1.4.0", "old")},
			ProviderMove{Behind: both[:1], Unlocked: talosOnly, Files: []MovedFile{
				{rel + versionsFile, inCapitals(current)},
				{rel + providerLock, lockEntry(sopsAddress, "1.4.1", "newsops")},
			}},
		},
		"no lock file": {
			map[string]string{"main.tf": moduleCall, versionsFile: behind},
			ProviderMove{Behind: talosOnly, Files: []MovedFile{{rel + versionsFile, current}, {rel + providerLock, wanted}}},
		},
		"no lock file, and a provider of the adopter that versions.tf does not state": {
			map[string]string{"main.tf": moduleCall, "own.tf": "resource \"random_id\" \"a\" {}\n", versionsFile: behind},
			ProviderMove{Behind: talosOnly, Unlocked: both, Files: []MovedFile{{rel + versionsFile, current}}},
		},
		"no lock file, and a module of the adopter": {
			map[string]string{"main.tf": moduleCall, "own.tf": "module \"own\" {\n  source = \"./own\"\n}\n", versionsFile: behind},
			ProviderMove{Behind: talosOnly, Unlocked: both, Files: []MovedFile{{rel + versionsFile, current}}},
		},
		"no lock file, and a provider of the adopter that only versions.tf states": {
			map[string]string{"main.tf": moduleCall, versionsFile: needs(`"1.4.1"`, `"0.12.0"`, ownNeed)},
			ProviderMove{Behind: talosOnly, Unlocked: both, Files: []MovedFile{{rel + versionsFile, needs(`"1.4.1"`, `"0.13.0"`, ownNeed)}}},
		},
		"a lock file without one of them": {
			map[string]string{"main.tf": moduleCall, versionsFile: behind, providerLock: short},
			ProviderMove{Behind: talosOnly, Unlocked: talosOnly, Files: []MovedFile{{rel + versionsFile, current}}},
		},
		"a version that is not plain text": {
			map[string]string{"main.tf": moduleCall, versionsFile: needs(`"1.4.1"`, `("0.12.0")`, ""), providerLock: oldLock},
			ProviderMove{Left: "a version in versions.tf is not written as a plain value", Behind: talosOnly},
		},
		"stated in another file": {
			map[string]string{"main.tf": moduleCall, "providers.tf": behind, versionsFile: "terraform {}\n", providerLock: oldLock},
			ProviderMove{Left: "providers.tf states them, not versions.tf", Behind: talosOnly},
		},
		"JSON that requires providers": {
			map[string]string{"main.tf": moduleCall, "own.tf.json": `{"terraform": {"required_providers": {}}}`, versionsFile: behind, providerLock: oldLock},
			ProviderMove{Left: "own.tf.json may state them too, and is JSON or does not parse", Behind: talosOnly},
		},
		"JSON that requires none": {
			map[string]string{"main.tf": moduleCall, "own.tf.json": `{"output": {"a": {"value": 1}}}`, versionsFile: behind, providerLock: oldLock},
			ProviderMove{Behind: talosOnly, Files: []MovedFile{
				{rel + versionsFile, current},
				{rel + providerLock, short + "\n" + lockEntry(talosAddress, "0.13.0", "newtalos")},
			}},
		},
		"a lock file that does not parse": {
			map[string]string{"main.tf": moduleCall, versionsFile: behind, providerLock: "<<<<<<< ours\n"},
			ProviderMove{Left: ".terraform.lock.hcl does not parse", Behind: both},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := MoveProviders(rootWith(t, c.files), "ci", []byte(wanted))
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, %v\nwant %+v", got, err, c.want)
			}
		})
	}
}

func TestMoveProvidersLeavesALinkedFile(t *testing.T) {
	wanted := lockEntry(sopsAddress, "1.4.1", "new")
	root := rootWith(t, map[string]string{"shared": needs(`"1.4.0"`, `"0.13.0"`, ""), providerLock: lockEntry(sopsAddress, "1.4.0", "old")})
	if err := os.Symlink("shared", filepath.Join(root, "tofu", "clusters", "ci", versionsFile)); err != nil {
		t.Fatal(err)
	}
	got, err := MoveProviders(root, "ci", []byte(wanted))
	if err != nil || len(got.Files) != 0 || !strings.Contains(got.Left, "is a link") {
		t.Errorf("got %+v, %v", got, err)
	}
}
