// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

const withAddress = hostsAddressKey + ": https://ingest.example.com\nother: a\nsops: {}\n"

func TestTheHostsAddressIsTakenOutWithSops(t *testing.T) {
	t.Parallel()
	failed := errors.New("exit status 1")
	for name, c := range map[string]struct {
		secrets string // empty for no file
		sops    func(root string) error
		runs    int
		changed bool
		stop    string // the reason of the stop, for the secrets file
	}{
		"no secrets file":     {},
		"without the address": {secrets: "other: a\nsops: {}\n"},
		"taken out": {secrets: withAddress, runs: 1, changed: true,
			sops: func(root string) error {
				updatetest.Write(t, root, hostsSecretsFile, "other: a\nsops: {}\n")
				return nil
			}},
		"sops fails": {secrets: withAddress, runs: 1, changed: true, sops: func(string) error { return failed },
			stop: "sops could not take out " + hostsAddressKey + ", which has no effect any more. sops' own message is above. Settle what it names; going on tries again"},
		"sops leaves it": {secrets: withAddress, runs: 1, changed: true, sops: func(string) error { return nil },
			stop: "sops could not take out " + hostsAddressKey + ", which has no effect any more. sops' own message is above. Settle what it names; going on tries again"},
	} {
		files := map[string]string{"notes.md": hostsAddressKey + "\n"}
		if c.secrets != "" {
			files[hostsSecretsFile] = c.secrets
		}
		root, runs := repoOf(t, files), 0
		changed, err := HostsAddress{}.Continue(Env{Root: root, Run: func(dir, tool string, args ...string) error {
			runs++
			if got, want := strings.Join(append([]string{tool}, args...), " "), "mise exec sops -- sops unset "+hostsSecretsFile+` ["`+hostsAddressKey+`"]`; got != want {
				t.Errorf("%s: ran %s, want %s", name, got, want)
			}
			return c.sops(dir)
		}})
		if runs != c.runs || slices.Equal(changed, []string{hostsSecretsFile}) != c.changed {
			t.Errorf("%s: ran sops %d times, changed %v", name, runs, changed)
		}
		var stop *Stop
		if c.stop == "" && err != nil || c.stop != "" && (!errors.As(err, &stop) || !slices.Equal(stop.Files, []Unsettled{{File: hostsSecretsFile, Why: c.stop}})) {
			t.Errorf("%s: got %v, want a stop for %q", name, err, c.stop)
		}
	}
}

func TestEveryOtherUseOfTheHostsAddressIsThePersonsToSettle(t *testing.T) {
	t.Parallel()
	const use = "url: \"{{ " + hostsAddressKey + " }}\"\n"
	const copied = "ansible/collections/ansible_collections/example/host"
	root := repoOf(t, map[string]string{
		"ansible/site.yml":            "# " + hostsAddressKey + "\n; " + hostsAddressKey + "\n" + use + use,
		"ansible/README.md":           use,
		"ansible/other.sops.yaml":     hostsAddressKey + ": a\n",
		"ansible/longer.yml":          "my_" + hostsAddressKey + ": a\n",
		copied + "/roles/a/tasks.yml": use,
		"ansible/removed.yml":         use,
	})
	inGit(t, root, "rm", "-q", "--cached", "ansible/removed.yml")
	link(t, root, "/elsewhere", "ansible/linked.yml")
	inGit(t, root, "add", "ansible/linked.yml")
	got, err := usesOfHostsAddress(root)
	if err != nil {
		t.Fatal(err)
	}
	why := func(line, advice string) string {
		return "conflict: line " + line + " has " + hostsAddressKey + ", the hosts' own address, which has no effect any more. " + advice + "; hosts send to observability.ingest in autark8s.yaml"
	}
	want := []Unsettled{
		{copied + "/roles/a/tasks.yml", Rechecked, why("1", "It is in a copy of a collection, so don't edit it: put a version without the name there, or stop tracking the copy with `git rm -r --cached "+copied+"` if `mise run ansible-deps` installs it")},
		{"ansible/other.sops.yaml", Rechecked, why("1", "Take it out with `sops edit`")},
		{"ansible/site.yml", Rechecked, why("3", "Take it out")},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
}

func TestTheCLIsFilesReplaceOnlyWhatGitKeeps(t *testing.T) {
	t.Parallel()
	const mine = "[tools.autark8s]\nversion = \"v0.2.0\"\n\n[tools]\nsops = \"1\"\nmine = \"1\"\n"
	pins, err := project.Pins()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		files map[string]string // tracked
		there string            // the pins file, untracked; empty for none
		owned []string
		want  string
	}{
		"new":                         {},
		"tracked":                     {files: map[string]string{project.PinsPath: "old\n"}},
		"untracked, with its content": {there: string(pins)},
		"untracked, of this update":   {there: "half\n", owned: []string{project.PinsPath}},
		"untracked":                   {there: "mine\n", want: project.PinsPath + " is untracked: move it outside the project before update --continue"},
		"ignored":                     {files: map[string]string{".gitignore": ".mise/\n"}, want: project.PinsPath + " is ignored: remove the ignore rule before update --continue, and commit that edit after the update"},
	} {
		files := map[string]string{miseFile: mine}
		for file, text := range c.files {
			files[file] = text
		}
		root := repoOf(t, files)
		if c.there != "" {
			updatetest.Write(t, root, project.PinsPath, c.there)
		}
		var out strings.Builder
		changed, err := useEmbeddedTools(Env{Root: root, Version: "v0.2.0", Out: &out}, c.owned)
		says(t, name, root, err, c.want)
		if c.want != "" {
			if len(changed) > 0 || updatetest.Read(t, root, miseFile) != mine {
				t.Errorf("%s: the refusal changed %v", name, changed)
			}
			continue
		}
		if want := []string{project.PinsPath, project.CompletionPath, miseFile}; !slices.Equal(changed, want) || updatetest.Read(t, root, project.PinsPath) != string(pins) {
			t.Errorf("%s: changed %v, want %v", name, changed, want)
		}
		if want := "mise.toml pins sops itself: the project runs that, not the pin of v0.2.0 in " + project.PinsPath + "\n"; out.String() != want {
			t.Errorf("%s: printed %q, want %q", name, out.String(), want)
		}
	}
}

func TestOnlyAFileGitOrTheUpdateKeepsIsRaised(t *testing.T) {
	t.Parallel()
	behind := func(doc []byte) ([]finding, error) {
		if !strings.HasPrefix(string(doc), "a: 1") {
			return nil, nil
		}
		return []finding{{what: "a", raised: "2", edits: []textEdit{{3, 4, "2"}}}}, nil
	}
	const file = "list.yml"
	for name, c := range map[string]struct {
		tracked bool
		changed []string
		text    string
		wrote   bool
		said    string
	}{
		"tracked":        {tracked: true, text: "a: 1\n", wrote: true},
		"of this update": {changed: []string{file}, text: "a: 1\n", wrote: true},
		"untracked":      {text: "a: 1\n", said: "left the versions in list.yml as it is: git does not track it; raise a to 2 yourself\n"},
		"not behind":     {tracked: true, text: "a: 3\n"},
	} {
		files := map[string]string{}
		if c.tracked {
			files[file] = c.text
		}
		root := repoOf(t, files)
		updatetest.Write(t, root, file, c.text)
		var out strings.Builder
		st := &state{Pending: &pending{Changed: c.changed}}
		wrote, err := raiseVersions{st}.raise(Env{Root: root, Out: &out}, file, behind)
		if err != nil || wrote != c.wrote || out.String() != c.said {
			t.Errorf("%s: wrote %v, %v, printed %q", name, wrote, err, out.String())
		}
		want := c.text
		if c.wrote {
			want = "a: 2\n"
		}
		if got := updatetest.Read(t, root, file); got != want || slices.Contains(st.Pending.Changed, file) != c.wrote {
			t.Errorf("%s: the file is %q, want %q, and the update's are %v", name, got, want, st.Pending.Changed)
		}
	}
}
