// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creack/pty"

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// googleKey is a made-up key file: its string has escaped line breaks, and the file ends in a line break.
const googleKey = "{\n  \"private_key\": \"-----BEGIN MADE-UP-----\\nabc=\\n-----END-----\\n\",\n\t\"universe\": \"é <&>\"\n}\n"

func TestAKeyFileIsTheSameTextFromAPromptAFileAndStdin(t *testing.T) {
	quoted := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\t", "\\t").Replace(googleKey)
	mapping := "{\"key_json\": \"" + quoted + "\"}"
	folder := t.TempDir()
	keyPath, mappingPath := filepath.Join(folder, "key.json"), filepath.Join(folder, "mapping.json")
	writeFile(t, keyPath, googleKey)
	writeFile(t, mappingPath, mapping)
	for name, tc := range map[string]struct {
		in     io.Reader
		args   []string
		warned string
	}{
		"prompt": {typed("", "3", keyPath, "y"), nil, keyPath},
		"file":   {noTerminal(), []string{"--credentials", mappingPath, "--apply"}, mappingPath},
		"stdin":  {strings.NewReader(mapping), []string{"--credentials", "-", "--apply"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := newWriterProject(t)
			out := p.must(t, tc.in, append([]string{"main"}, tc.args...)...)
			p.holds(t, map[string]string{"key_json": googleKey})
			if strings.Contains(out, "MADE-UP") {
				t.Error("the key is in the output")
			}
			if warned := strings.Contains(out, "warning: delete "); warned != (tc.warned != "") || !strings.Contains(out, tc.warned) {
				t.Errorf("it should warn of %q:\n%s", tc.warned, out)
			}
		})
	}
}

func TestAWriterIsRefusedWithTheProjectAsItWas(t *testing.T) {
	good := "key_id: " + firstID + "\ntoken: " + firstToken + "\n"
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, p writerProject)
		in      io.Reader
		args    []string
		named   []string
	}{
		"nothing given outside a terminal": {in: noTerminal(), args: []string{"main", "--apply"}, named: []string{"missing --credentials", "access key: key_id, token, session (optional)"}},
		"a part of a credential":           {in: strings.NewReader("session: " + firstID), args: []string{"main", "--credentials", "-", "--apply"}, named: []string{"the credentials on stdin: access key lacks key_id, token"}},
		"a value pasted as a name":         {in: strings.NewReader("{" + firstToken + ": x}"), args: []string{"main", "--credentials", "-", "--apply"}, named: []string{"a name that the driver does not take"}},
		"a value alone":                    {in: strings.NewReader(firstToken), args: []string{"main", "--credentials", "-", "--apply"}, named: []string{"not one JSON or YAML mapping"}},
		"broken YAML":                      {in: strings.NewReader("token: '" + firstToken), args: []string{"main", "--credentials", "-", "--apply"}, named: []string{"not one JSON or YAML mapping"}},
		"a value in place of the file":     {in: noTerminal(), args: []string{"main", "--credentials", firstToken, "--apply"}, named: []string{"the file of --credentials: it can't be read"}},
		"stdin that is a terminal":         {in: typed(good), args: []string{"main", "--credentials", "-"}, named: []string{"a terminal would show them"}},
		"an empty identity":                {in: noTerminal(), args: []string{"main", "--writer", ""}, named: []string{"--writer is empty"}},
		"an unknown provider":              {in: noTerminal(), args: []string{"mian", "--credentials", "-"}, named: []string{"\"mian\"", "the project has main"}},
		"an identity the driver can't grant": {
			prepare: func(t *testing.T, _ writerProject) { dnstest.Capabilities(t, "fake", "zones") },
			in:      strings.NewReader(good), args: []string{"main", "--writer", writerIdentity, "--credentials", "-", "--apply"}, named: []string{"the driver of main can't grant", "leave --writer out"},
		},
		"a rule that leaves them readable": {
			prepare: func(t *testing.T, p writerProject) {
				p.write(t, ".sops.yaml", strings.Replace(p.read(t, ".sops.yaml"), "^(data|stringData)$", "^key_id$", 1))
			},
			in: strings.NewReader(good), args: []string{"main", "--credentials", "-", "--apply"}, named: []string{"would hold stringData.token in clear"},
		},
		"a sops that fails and repeats its input": {
			prepare: func(t *testing.T, _ writerProject) { tooltest.Stub(t, "sops", "cat >&2; exit 3") },
			in:      strings.NewReader(good), args: []string{"main", "--credentials", "-", "--apply"}, named: []string{"sops failed with exit status 3"},
		},
		"the project's own without an admin's key": {
			prepare: func(t *testing.T, _ writerProject) {
				os.Unsetenv("SOPS_AGE_KEY")
				t.Setenv("XDG_CONFIG_HOME", t.TempDir())
				t.Setenv("HOME", t.TempDir())
			},
			in: noTerminal(), args: []string{"main", "--same-credentials", "--apply"}, named: []string{"dns/main.sops.yaml", "no key here opens it"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newWriterProject(t)
			if tc.prepare != nil {
				tc.prepare(t, p)
			}
			p.refused(t, tc.in, tc.args, tc.named...)
		})
	}
}

func TestAWriterThatIsNotConfirmedChangesNothing(t *testing.T) {
	good := "{key_id: " + firstID + ", token: " + firstToken + "}"
	for name, tc := range map[string]struct {
		in   io.Reader
		args []string
		says string
	}{
		"piped without --apply": {strings.NewReader(good), []string{"--credentials", "-"}, dryRunMessage},
		"a no":                  {typed(writerIdentity, "1", firstID, firstToken, "", "n"), nil, "nothing changed"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newWriterProject(t)
			before := projectTree(t, p.root)
			out := p.must(t, tc.in, append([]string{"main"}, tc.args...)...)
			contains(t, out, "would create "+writerFile, tc.says)
			if after := projectTree(t, p.root); len(after) != len(before) || after[filepath.Join(p.root, writerCluster)] != before[filepath.Join(p.root, writerCluster)] {
				t.Error("the project changed")
			}
		})
	}
}

func TestATerminalAsksForWhatAFileLacks(t *testing.T) {
	p := newWriterProject(t)
	file := filepath.Join(t.TempDir(), "writer.yaml")
	writeFile(t, file, "key_id: "+firstID+"\n")
	out := p.must(t, typed("", firstToken, "y"), "main", "--credentials", file)
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})
	if strings.Contains(out, "key_id, ID of the key (hidden)") || strings.Contains(out, "credential type:") {
		t.Errorf("it asked for what the file has or says:\n%s", out)
	}
}

func TestAWriterForADriverThatCannotGrantIsNotAskedForAnIdentity(t *testing.T) {
	p := newWriterProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	out := p.must(t, typed("2", "made-up-role", "/token", "y"), "main")
	p.holds(t, map[string]string{"role": "made-up-role", "token_file": "/token"})
	contains(t, out, "the driver of main can't grant a writer its zones")
	if got := p.identity(t); got != "" {
		t.Errorf("the identity is %q", got)
	}
}

func TestTheProviderIsAskedForOnlyWhenTheClusterWritesAtSeveral(t *testing.T) {
	good := "{key_id: " + firstID + ", token: " + firstToken + "}"
	p := newWriterProject(t)
	p.must(t, strings.NewReader(good), "--credentials", "-", "--apply")
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})

	p = newWriterProject(t)
	was := p.read(t, "autark8s.yaml")
	p.write(t, "autark8s.yaml", strings.Replace(strings.Replace(was,
		"providers: {", "providers: { other: { driver: fake, credentials: dns/other.sops.yaml, image: registry.example.com/adi-driver-fake },", 1),
		"dev.example.com: { provider: main, parent: example.com }", "dev.example.com: { provider: other }", 1))
	p.refused(t, strings.NewReader(good), []string{"--credentials", "-", "--apply"}, "missing <provider>")
	p.must(t, typed("elsewhere", "main", "", "1", firstID, firstToken, "", "y"))
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})
}

func TestAnIdentityThatIsStatedAlreadyChangesNothing(t *testing.T) {
	p := newWriterProject(t)
	p.must(t, strings.NewReader("{key_id: "+firstID+", token: "+firstToken+"}"), "main", "--writer", writerIdentity, "--credentials", "-", "--apply")
	out := p.must(t, neverRead{t}, "main", "--writer", writerIdentity)
	contains(t, out, "nothing changed")
}

// neverRead is a terminal on which a question fails the test.
type neverRead struct{ t *testing.T }

func (neverRead) IsTerminal() bool { return true }

func (r neverRead) Read([]byte) (int, error) {
	r.t.Error("it asked a question")
	return 0, errors.New("no answer")
}

func TestAWriterFileThatIsALinkIsRefusedBeforeAnyQuestion(t *testing.T) {
	good := "{key_id: " + firstID + ", token: " + firstToken + "}"
	for name, target := range map[string]string{"to a file": "dns/main.sops.yaml", "to nothing": "gone.sops.yaml"} {
		t.Run(name, func(t *testing.T) {
			p := newWriterProject(t)
			if err := os.Symlink(filepath.Join(p.root, target), filepath.Join(p.root, writerFile)); err != nil {
				t.Fatal(err)
			}
			before := p.read(t, "dns/main.sops.yaml")
			for _, run := range []struct {
				in   io.Reader
				args []string
			}{{neverRead{t}, []string{"main"}}, {strings.NewReader(good), []string{"main", "--credentials", "-", "--apply"}}} {
				out, err := runIn(t, run.in, append([]string{"--project", p.root, "cluster", "dns", "writer", "add", "ci"}, run.args...)...)
				if err == nil {
					t.Fatalf("accepted:\n%s", out)
				}
				contains(t, err.Error(), writerFile, "symbolic link", "replace the link with a file")
				if strings.Contains(out, "would ") {
					t.Errorf("it is refused after the preview:\n%s", out)
				}
			}
			if p.read(t, "dns/main.sops.yaml") != before {
				t.Error("the file that the link names changed")
			}
		})
	}
}

func TestStdinThatIsATerminalIsRefusedBeforeAnyQuestion(t *testing.T) {
	p := newWriterProject(t)
	p.refused(t, neverRead{t}, []string{"main", "--credentials", "-"}, "a terminal would show them")
}

func TestATerminalGivenAsTheCredentialsFileIsRefusedUnread(t *testing.T) {
	keys, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { keys.Close(); tty.Close() })
	if _, err := keys.WriteString("key_id: " + firstID + "\ntoken: " + firstToken + "\n\x04"); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "key.json")
	writeFile(t, keyFile, googleKey)
	p := newWriterProject(t)
	p.refused(t, noTerminal(), []string{"main", "--credentials", tty.Name(), "--apply"}, "the file of --credentials", "a terminal would show them")
	out := p.must(t, typed("", "3", tty.Name(), keyFile, "n"), "main")
	contains(t, out, "a terminal would show them")
}

func TestSpacesAroundATypedCredentialAreKept(t *testing.T) {
	p := newWriterProject(t)
	p.must(t, typed(" "+writerIdentity+" ", " 1 ", firstID, "  "+firstToken+"\t ", "", " y "), "main")
	p.holds(t, map[string]string{"key_id": firstID, "token": "  " + firstToken + "\t "})
	if got := p.identity(t); got != writerIdentity {
		t.Errorf("the identity is %q", got)
	}
}

func TestAReadableFileIsWarnedOfHoweverTheRunEnds(t *testing.T) {
	good := "key_id: " + firstID + "\ntoken: " + firstToken + "\n"
	for name, tc := range map[string]struct {
		text    string
		in      io.Reader
		args    []string
		prepare func(t *testing.T, p writerProject)
	}{
		"a dry run":              {text: good, in: noTerminal()},
		"a no":                   {text: good, in: typed("", "n")},
		"text that is no YAML":   {text: "token: '" + firstToken, in: noTerminal()},
		"a part of a credential": {text: "key_id: " + firstID, in: noTerminal()},
		"no answer for the rest": {text: "key_id: " + firstID, in: typed("")},
		"a sops that fails": {text: good, in: noTerminal(), args: []string{"--apply"}, prepare: func(t *testing.T, _ writerProject) {
			tooltest.Stub(t, "sops", "exit 3")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newWriterProject(t)
			if tc.prepare != nil {
				tc.prepare(t, p)
			}
			file := filepath.Join(t.TempDir(), "writer.yaml")
			writeFile(t, file, tc.text)
			out, _ := p.add(t, tc.in, append([]string{"main", "--credentials", file}, tc.args...)...)
			contains(t, out, "warning: delete "+file)
			if strings.Contains(out, "encrypted") {
				t.Errorf("it claims that something was encrypted:\n%s", out)
			}
		})
	}
	t.Run("a multiline field's file", func(t *testing.T) {
		p := newWriterProject(t)
		file := filepath.Join(t.TempDir(), "key.json")
		writeFile(t, file, googleKey)
		contains(t, p.must(t, typed("", "3", file, "n"), "main"), "warning: delete "+file)
	})
}

func TestAnIdentityAloneNeedsNoDriverThatDescribesItself(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	os.Unsetenv("ADI_FAKE_DESCRIBES_fake")
	p.must(t, noTerminal(), "main", "--writer", writerIdentity, "--apply")
	if got := p.identity(t); got != writerIdentity {
		t.Errorf("the identity is %q", got)
	}
}

func TestCredentialsFromAPipeGivenByPath(t *testing.T) {
	out, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if _, err := in.WriteString("{key_id: " + firstID + ", token: " + firstToken + "}"); err != nil {
		t.Fatal(err)
	}
	in.Close()
	p := newWriterProject(t)
	said := p.must(t, noTerminal(), "main", "--credentials", fmt.Sprintf("/dev/fd/%d", out.Fd()), "--apply")
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})
	if strings.Contains(said, "warning: delete") {
		t.Errorf("it warns of a pipe:\n%s", said)
	}
}
