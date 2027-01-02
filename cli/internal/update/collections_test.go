// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
	"regexp"
	"strings"
	"testing"
)

func TestAProjectsCollectionsMoveFromGalaxyToGitHub(t *testing.T) {
	t.Parallel()
	five := []string{"ansible.posix", "community.general", "community.crypto", "community.libvirt", "community.sops"}
	galaxy := func(version string, names ...string) string {
		out := ""
		for _, name := range names {
			out += "  - name: " + name + "\n    version: " + version + "\n"
		}
		return out
	}
	without := func(name string) (rest []string) {
		for _, n := range five {
			if n != name {
				rest = append(rest, n)
			}
		}
		return rest
	}
	crypto := updatetest.FromGitHub(t, "community.crypto")
	cryptoURL := regexp.MustCompile(`https://\S+`).FindString(crypto)
	cryptoPin := strings.TrimSpace(updatetest.PinnedCommit.FindString(crypto))
	commit, version, _ := strings.Cut(strings.TrimPrefix(cryptoPin, "version: "), " # ")
	generalVersion := regexp.MustCompile(`# (\S+)\n$`).FindStringSubmatch(updatetest.FromGitHub(t, "community.general"))[1]
	noVersion := strings.Replace(crypto, " # "+version, " # ours", 1)

	for _, tc := range []struct {
		name, entries, want string
		left                []string
		install             string
	}{
		{
			name:    "older versions, and the missing sixth",
			entries: galaxy("0.0.1", five...),
			want:    updatetest.FromGitHub(t, append(five, inventoryFiltering)...),
			install: starterInstall,
		},
		{
			name: "comments, order and quotes stay",
			entries: "  # Ours first.\n" + galaxy("0.0.1", "community.sops") +
				"  - name: 'community.crypto' # keys\n    type: galaxy\n    version: \"0.0.1\" # as tested\n  # The rest.\n" +
				galaxy("0.0.1", "ansible.posix", "community.general", "community.libvirt", inventoryFiltering) + "# The end.\n",
			want: "  # Ours first.\n" + updatetest.FromGitHub(t, "community.sops") +
				"  - name: '" + cryptoURL + "' # keys\n    type: git\n    version: \"" + commit + "\" # " + version + " # as tested\n  # The rest.\n" +
				updatetest.FromGitHub(t, "ansible.posix", "community.general", "community.libvirt") +
				strings.TrimPrefix(updatetest.FromGitHub(t, inventoryFiltering), regexp.MustCompile(`^  #.*\n`).FindString(updatetest.FromGitHub(t, inventoryFiltering))) + "# The end.\n",
			install: starterInstall,
		},
		{
			name:    "a newer version stays",
			entries: galaxy("0.0.1", "ansible.posix") + galaxy("999.0.0", "community.general") + galaxy("0.0.1", "community.crypto", "community.libvirt", "community.sops"),
			want:    updatetest.FromGitHub(t, "ansible.posix") + galaxy("999.0.0", "community.general") + updatetest.FromGitHub(t, "community.crypto", "community.libvirt", "community.sops", inventoryFiltering),
			left: []string{
				"left community.general in ansible/requirements.yml as it is: 999.0.0 is newer than " + generalVersion + ", which a new project takes from GitHub",
				taskLeft("community.general", ""),
			},
			install: galaxyInstall,
		},
		{
			name: "a range, a source, signatures and one line stay",
			entries: "  - name: ansible.posix\n    version: \">=1.0.0\"\n  - name: community.general\n    version: 0.0.1\n    source: https://hub.example.com\n" +
				"  - name: community.crypto\n    version: 0.0.1\n    signatures: [file:///a.asc]\n  - {name: community.libvirt, version: 0.0.1}\n",
			want: "  - name: ansible.posix\n    version: \">=1.0.0\"\n  - name: community.general\n    version: 0.0.1\n    source: https://hub.example.com\n" +
				"  - name: community.crypto\n    version: 0.0.1\n    signatures: [file:///a.asc]\n  - {name: community.libvirt, version: 0.0.1}\n",
			left: []string{
				"left ansible.posix in ansible/requirements.yml as it is: its version is not one exact version",
				"left community.general in ansible/requirements.yml as it is: it comes from another source",
				"left community.crypto in ansible/requirements.yml as it is: its \"signatures\" can't go with an entry from GitHub",
				"left community.libvirt in ansible/requirements.yml as it is: it is not written as a plain value",
				taskLeft(allSix, ""),
			},
			install: galaxyInstall,
		},
		{
			name:    "a commit behind moves with the version beside it",
			entries: updatetest.FromGitHub(t, append(without("community.crypto"), inventoryFiltering)...) + strings.Replace(crypto, cryptoPin, "version: "+updatetest.NoCommit+" # v0.0.1, as tested", 1),
			want:    updatetest.FromGitHub(t, append(without("community.crypto"), inventoryFiltering)...) + strings.Replace(crypto, cryptoPin, "version: "+commit+" # v"+version+", as tested", 1),
			install: starterInstall,
		},
		{
			name:    "a commit without a version stays",
			entries: updatetest.FromGitHub(t, append(without("community.crypto"), inventoryFiltering)...) + noVersion,
			want:    updatetest.FromGitHub(t, append(without("community.crypto"), inventoryFiltering)...) + noVersion,
			left:    []string{"left community.crypto in ansible/requirements.yml as it is: no comment beside its commit starts with a version to compare"},
			install: starterInstall,
		},
		{
			name:    "a branch stays",
			entries: updatetest.FromGitHub(t, append(without("community.crypto"), inventoryFiltering)...) + strings.Replace(crypto, cryptoPin, "version: main", 1),
			want:    updatetest.FromGitHub(t, append(without("community.crypto"), inventoryFiltering)...) + strings.Replace(crypto, cryptoPin, "version: main", 1),
			left:    []string{"left community.crypto in ansible/requirements.yml as it is: its version is not a commit"},
			install: starterInstall,
		},
		{
			name:    "the sixth is not added to a list that did not move",
			entries: updatetest.FromGitHub(t, five...),
			want:    updatetest.FromGitHub(t, five...),
			left:    []string{taskLeft(inventoryFiltering, "")},
			install: galaxyInstall,
		},
		{
			name:    "a collection the project removed stays out",
			entries: galaxy("0.0.1", without("community.sops")...),
			want:    updatetest.FromGitHub(t, append(without("community.sops"), inventoryFiltering)...),
			left:    []string{taskLeft("community.sops", "")},
			install: galaxyInstall,
		},
		{
			name:    "the project's own collection may need others",
			entries: galaxy("0.0.1", five...) + galaxy("1.0.0", "example.own"),
			want:    updatetest.FromGitHub(t, append(five, inventoryFiltering)...) + galaxy("1.0.0", "example.own"),
			left:    []string{taskLeft("", "example.own")},
			install: galaxyInstall,
		},
		{
			name:    "a changed task",
			entries: galaxy("0.0.1", five...),
			want:    updatetest.FromGitHub(t, append(five, inventoryFiltering)...),
			left:    []string{taskLeft("", "")},
			install: "ansible-galaxy collection install --force -r ansible/requirements.yml -p ansible/collections",
		},
		{
			name:    "the project's own sources are named by line, not by a URL with credentials",
			entries: galaxy("0.0.1", five...) + "  - name: https://user:secret@example.com/own.git\n    type: git\n    version: main\n  - https://user:secret@example.com/own.tar.gz\n  - example.own:1.0.0\n",
			want: updatetest.FromGitHub(t, append(five, inventoryFiltering)...) +
				"  - name: https://user:secret@example.com/own.git\n    type: git\n    version: main\n  - https://user:secret@example.com/own.tar.gz\n  - example.own:1.0.0\n",
			left:    []string{taskLeft("", "the entry on line 23, the entry on line 26, example.own")},
			install: galaxyInstall,
		},
		{
			name:    "a flag of another command is not the install's",
			entries: galaxy("0.0.1", five...),
			want:    updatetest.FromGitHub(t, append(five, inventoryFiltering)...),
			left:    []string{taskLeft("", "")},
			install: "echo -n installing && " + galaxyInstall + " && echo --no-deps",
		},
		{
			name:    "a changed task that installs the list alone",
			entries: galaxy("0.0.1", five...),
			want:    updatetest.FromGitHub(t, append(five, inventoryFiltering)...),
			install: "echo installing && ansible-galaxy collection install --force -n -r ansible/requirements.yml",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			list := updatetest.ListAt("v0.2.0", tc.entries)
			want := updatetest.ListAt("v0.2.0", tc.want)
			mise := legacyText(t, "legacy-mise.toml.tmpl")
			wantMise := edit(t, mise, galaxyInstall, tc.install)
			if tc.install != starterInstall {
				mise = wantMise
			}
			texts := map[string]string{ansibleFile: list, "mise.toml": mise}

			for _, run := range []string{"first", "second"} {
				raised, left := raiseTexts(t, texts)

				assertTexts(t, raised, map[string]string{ansibleFile: want, "mise.toml": wantMise})
				if got, want := strings.Join(left, "\n"), strings.Join(tc.left, "\n"); got != want {
					t.Errorf("%s run left:\n%s\nwant:\n%s", run, got, want)
				}
				texts = raised
			}
		})
	}
}

func TestTheInstallTaskOfAnEarlierStarterBecomesTheStarters(t *testing.T) {
	t.Parallel()
	legacy := legacyText(t, "legacy-mise.toml.tmpl")
	for _, tc := range []struct{ name, task, want string }{
		{"as a starter wrote it", listInstall, starterInstall},
		{"with an edit", listInstall + " --force", listInstall + " --force"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requirements := updatetest.ListAt("v0.2.0", updatetest.FromGitHub(t, "ansible.posix", "community.general", "community.crypto", "community.libvirt", "community.sops", inventoryFiltering))

			raised, left := raiseTexts(t, map[string]string{ansibleFile: requirements, "mise.toml": edit(t, legacy, galaxyInstall, tc.task)})

			assertTexts(t, raised, map[string]string{ansibleFile: requirements, "mise.toml": edit(t, legacy, galaxyInstall, tc.want)})
			if len(left) != 0 {
				t.Errorf("left: %v", left)
			}
		})
	}
}
