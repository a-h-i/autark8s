// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

const (
	galaxyInstall = "ansible-galaxy collection install -r ansible/requirements.yml -p ansible/collections"
	listInstall   = "ansible-galaxy collection install --no-deps -r ansible/requirements.yml -p ansible/collections"
	filtering     = "community.library_inventory_filtering_v1"
	allSix        = "ansible.posix, community.general, community.crypto, community.libvirt, community.sops, " + filtering
)

// taskLeft is the line that says why the ansible-deps task stays: the collections still to take from GitHub, and those
// whose dependencies the list has to name.
func taskLeft(missing, others string) string {
	line := "left the ansible-deps task in mise.toml as it is: it can ask Ansible Galaxy; to install without it, "
	if missing != "" {
		line += "take " + missing + " from GitHub in ansible/requirements.yml as a new project does, then "
	}
	if others != "" {
		line += "list what " + others + " depends on in ansible/requirements.yml, then "
	}
	return line + "add --no-deps to its ansible-galaxy command"
}

// listAt is a requirements file with the platform's collection of the release and the entries.
func listAt(tag, entries string) string {
	return "collections:\n  - name: " + release.CollectionURL(tag) + "\n    type: url\n" + entries
}

// fromGitHub returns the starter's entry for each collection, as a new project has it, with the comment above it.
func fromGitHub(t *testing.T, names ...string) string {
	t.Helper()
	starter := newStarters(t, "v0.2.1")[requirementsFile]
	out := ""
	for _, name := range names {
		repository := regexp.QuoteMeta(strings.TrimSuffix(name, "_v1"))
		entry := regexp.MustCompile(`(?m)(^  #.*\n)?^  - name: \S+/` + repository + `\.git\n    type: git\n    version: \S+ # \S+\n`).FindString(starter)
		if entry == "" {
			t.Fatalf("the starter has no entry for %s", name)
		}
		out += entry
	}
	return out
}

func TestTheUpdateMovesTheCollectionsAndThenTheInstallTask(t *testing.T) {
	t.Parallel()
	five := []string{"ansible.posix", "community.general", "community.crypto", "community.libvirt", "community.sops"}
	entries := ""
	for _, name := range five {
		entries += "  - name: " + name + "\n    version: 0.0.1\n"
	}
	list := func(tag, entries string) string {
		return strings.Replace(listAt(tag, entries), "collections:", "collections: &deps", 1)
	}
	root := versionsProject(t, map[string]string{requirementsFile: list("v0.2.0", entries)})
	want := fromGitHub(t, append(five, filtering)...)

	for _, tag := range []string{"v0.2.1", "v0.2.2"} {
		res := raiseTo(t, root, "v0.2.0", "v0.2.1", tag)

		assertFiles(t, root, map[string]string{requirementsFile: list(tag, want)})
		if got := leftLines(res.out); got != nil {
			t.Errorf("%s left: %v", tag, got)
		}
		if got := read(t, root, "mise.toml"); !strings.Contains(got, "\nrun = \""+listInstall+"\"\n") {
			t.Errorf("%s: the task does not run %q:\n%s", tag, listInstall, got)
		}
	}
}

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
	crypto := fromGitHub(t, "community.crypto")
	cryptoURL := regexp.MustCompile(`https://\S+`).FindString(crypto)
	cryptoPin := strings.TrimSpace(pinnedCommit.FindString(crypto))
	commit, version, _ := strings.Cut(strings.TrimPrefix(cryptoPin, "version: "), " # ")
	generalVersion := regexp.MustCompile(`# (\S+)\n$`).FindStringSubmatch(fromGitHub(t, "community.general"))[1]
	noVersion := strings.Replace(crypto, " # "+version, " # ours", 1)

	for _, tc := range []struct {
		name, anchor, entries, want string
		left                        []string
		install                     string
	}{
		{
			name:    "older versions, and the missing sixth",
			entries: galaxy("0.0.1", five...),
			want:    fromGitHub(t, append(five, filtering)...),
			install: listInstall,
		},
		{
			name: "comments, order and quotes stay",
			entries: "  # Ours first.\n" + galaxy("0.0.1", "community.sops") +
				"  - name: 'community.crypto' # keys\n    type: galaxy\n    version: \"0.0.1\" # as tested\n  # The rest.\n" +
				galaxy("0.0.1", "ansible.posix", "community.general", "community.libvirt", filtering) + "# The end.\n",
			want: "  # Ours first.\n" + fromGitHub(t, "community.sops") +
				"  - name: '" + cryptoURL + "' # keys\n    type: git\n    version: \"" + commit + "\" # " + version + " # as tested\n  # The rest.\n" +
				fromGitHub(t, "ansible.posix", "community.general", "community.libvirt") +
				strings.TrimPrefix(fromGitHub(t, filtering), regexp.MustCompile(`^  #.*\n`).FindString(fromGitHub(t, filtering))) + "# The end.\n",
			install: listInstall,
		},
		{
			name:    "a newer version stays",
			entries: galaxy("0.0.1", "ansible.posix") + galaxy("999.0.0", "community.general") + galaxy("0.0.1", "community.crypto", "community.libvirt", "community.sops"),
			want:    fromGitHub(t, "ansible.posix") + galaxy("999.0.0", "community.general") + fromGitHub(t, "community.crypto", "community.libvirt", "community.sops", filtering),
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
			entries: fromGitHub(t, append(without("community.crypto"), filtering)...) + strings.Replace(crypto, cryptoPin, "version: "+noCommit+" # v0.0.1, as tested", 1),
			want:    fromGitHub(t, append(without("community.crypto"), filtering)...) + strings.Replace(crypto, cryptoPin, "version: "+commit+" # v"+version+", as tested", 1),
			install: listInstall,
		},
		{
			name:    "a commit without a version stays",
			entries: fromGitHub(t, append(without("community.crypto"), filtering)...) + noVersion,
			want:    fromGitHub(t, append(without("community.crypto"), filtering)...) + noVersion,
			left:    []string{"left community.crypto in ansible/requirements.yml as it is: no comment beside its commit starts with a version to compare"},
			install: listInstall,
		},
		{
			name:    "a branch stays",
			entries: fromGitHub(t, append(without("community.crypto"), filtering)...) + strings.Replace(crypto, cryptoPin, "version: main", 1),
			want:    fromGitHub(t, append(without("community.crypto"), filtering)...) + strings.Replace(crypto, cryptoPin, "version: main", 1),
			left:    []string{"left community.crypto in ansible/requirements.yml as it is: its version is not a commit"},
			install: listInstall,
		},
		{
			name:    "the sixth is not added to a list that did not move",
			entries: fromGitHub(t, five...),
			want:    fromGitHub(t, five...),
			left:    []string{taskLeft(filtering, "")},
			install: galaxyInstall,
		},
		{
			name:    "a collection the project removed stays out",
			entries: galaxy("0.0.1", without("community.sops")...),
			want:    fromGitHub(t, append(without("community.sops"), filtering)...),
			left:    []string{taskLeft("community.sops", "")},
			install: galaxyInstall,
		},
		{
			name:    "the project's own collection may need others",
			entries: galaxy("0.0.1", five...) + galaxy("1.0.0", "example.own"),
			want:    fromGitHub(t, append(five, filtering)...) + galaxy("1.0.0", "example.own"),
			left:    []string{taskLeft("", "example.own")},
			install: galaxyInstall,
		},
		{
			name:    "a changed task",
			entries: galaxy("0.0.1", five...),
			want:    fromGitHub(t, append(five, filtering)...),
			left:    []string{taskLeft("", "")},
			install: "ansible-galaxy collection install --force -r ansible/requirements.yml -p ansible/collections",
		},
		{
			name:    "the project's own sources are named by line, not by a URL with credentials",
			entries: galaxy("0.0.1", five...) + "  - name: https://user:secret@example.com/own.git\n    type: git\n    version: main\n  - https://user:secret@example.com/own.tar.gz\n  - example.own:1.0.0\n",
			want: fromGitHub(t, append(five, filtering)...) +
				"  - name: https://user:secret@example.com/own.git\n    type: git\n    version: main\n  - https://user:secret@example.com/own.tar.gz\n  - example.own:1.0.0\n",
			left:    []string{taskLeft("", "the entry on line 23, the entry on line 26, example.own")},
			install: galaxyInstall,
		},
		{
			name:    "a flag of another command is not the install's",
			entries: galaxy("0.0.1", five...),
			want:    fromGitHub(t, append(five, filtering)...),
			left:    []string{taskLeft("", "")},
			install: "echo -n installing && " + galaxyInstall + " && echo --no-deps",
		},
		{
			name:    "a changed task that installs the list alone",
			entries: galaxy("0.0.1", five...),
			want:    fromGitHub(t, append(five, filtering)...),
			install: "echo installing && ansible-galaxy collection install --force -n -r ansible/requirements.yml",
		},
		{
			name:    "a list with an anchor",
			anchor:  " &deps",
			entries: galaxy("0.0.1", five...),
			want:    fromGitHub(t, append(five, filtering)...),
			install: listInstall,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			list := strings.Replace(listAt("v0.2.0", tc.entries), "collections:", "collections:"+tc.anchor, 1)
			want := strings.Replace(listAt("v0.2.0", tc.want), "collections:", "collections:"+tc.anchor, 1)
			mise := legacyText(t, "legacy-mise.toml.tmpl")
			wantMise := replaceOnce(t, mise, galaxyInstall, tc.install)
			if tc.install != listInstall {
				mise = wantMise
			}
			texts := map[string]string{requirementsFile: list, "mise.toml": mise}

			for _, run := range []string{"first", "second"} {
				raised, left := raiseTexts(t, texts)

				assertTexts(t, raised, map[string]string{requirementsFile: want, "mise.toml": wantMise})
				if got, want := strings.Join(left, "\n"), strings.Join(tc.left, "\n"); got != want {
					t.Errorf("%s run left:\n%s\nwant:\n%s", run, got, want)
				}
				texts = raised
			}
		})
	}
}
