// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"strings"
	"testing"
)

func TestHelpIsAboutTheCommandAsked(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	for args, want := range map[string]string{
		"server create --help":            "--ssh-key",
		"record rm --help":                "all IPv4 addresses",
		"server create -h":                "--ssh-key",
		"server create -help":             "--ssh-key",
		"help server create":              "--ssh-key",
		"server rm srv-1 --help=false":    "autark8s-dev server rm",
		"server rm srv-1 -h=false":        "autark8s-dev server rm",
		"server rm srv-1 -help=0":         "autark8s-dev server rm",
		"server rm srv-1 --help --help=0": "autark8s-dev server rm",
	} {
		status, stdout, stderr := cli(strings.Fields(args)...)
		if status != 0 || stderr != "" || !strings.Contains(stdout, want) || strings.Contains(stdout, "vswitch create") {
			t.Errorf("%s: exit %d, printed %q and %q", args, status, stdout, stderr)
		}
	}
	for _, args := range []string{"--help", "help", "server --help"} {
		status, stdout, stderr := cli(strings.Fields(args)...)
		if status != 0 || stderr != "" || !strings.Contains(stdout, "Available Commands:") {
			t.Errorf("%s: exit %d, printed %q and %q", args, status, stdout, stderr)
		}
	}
	for _, args := range []string{"", "server", "completion"} {
		status, stdout, stderr := cli(strings.Fields(args)...)
		if status != 2 || stdout != "" || !strings.Contains(stderr, "Available Commands:") {
			t.Errorf("%q: exit %d, printed %q and %q", args, status, stdout, stderr)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("sent %+v", *requests)
	}
}

func TestAnUnknownCommandIsNamedAndNeverSucceeds(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	for args, want := range map[string]string{
		"sever ls":                   `there is no command "sever". Did you mean "server"?`,
		"sever --help":               `there is no command "sever". Did you mean "server"?`,
		"sever --version":            `there is no command "sever". Did you mean "server"?`,
		"server lss --namespace dev": `there is no command "server lss". Did you mean "server ls"?`,
		"server lss -h":              `there is no command "server lss". Did you mean "server ls"?`,
		"server frobnicate":          `there is no command "server frobnicate".`,
		"help sever":                 `there is no command "sever". Did you mean "server"?`,
		"help server lss":            `there is no command "server lss". Did you mean "server ls"?`,
		"completion nope":            `there is no command "completion nope".`,
		// A short word is two edits from commands that do something else.
		"ca ls": `there is no command "ca ls".`,
	} {
		status, stdout, stderr := cli(strings.Fields(args)...)
		first, _, _ := strings.Cut(stderr, "\n")
		if status != 2 || stdout != "" || first != "autark8s-dev: "+want {
			t.Errorf("%s: exit %d, printed %q and %q", args, status, stdout, stderr)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("sent %+v", *requests)
	}
}

func TestAFlagBeforeTheCommandSendsNothing(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	for _, args := range []string{"--json server ls", "server --json ls", "server --json --json ls", "server --namespace dev rm srv-1",
		"server --help ls", "--help server ls", "--version server ls"} {
		status, stdout, stderr := cli(strings.Fields(args)...)
		if status != 2 || stdout != "" || !strings.Contains(stderr, "name the command first") {
			t.Errorf("%s: exit %d, printed %q and %q", args, status, stdout, stderr)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("sent %+v", *requests)
	}
}

func TestALongFlagMayHaveOneDash(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	status, _, stderr := cli("namespace", "create", "-gateway", "198.51.100.1/24", "dev", "-gateway=203.0.113.1/28", "-json")
	want := `{"gateways":["198.51.100.1/24","203.0.113.1/28"]}`
	if status != 0 || len(*requests) != 1 || strings.TrimSpace((*requests)[0].body) != want {
		t.Fatalf("exit %d, sent %+v: %q", status, *requests, stderr)
	}
}

func TestAWrongUseNamesTheMistake(t *testing.T) {
	fakeEngine(t, answer(dev))
	for args, want := range map[string]string{
		"server ls --bogus":            "autark8s-dev: unknown flag: --bogus",
		"server ls -bogus":             "autark8s-dev: unknown flag: --bogus",
		"server show":                  "autark8s-dev: wrong arguments for server show",
		"namespace create d --gateway": "autark8s-dev: flag needs an argument: --gateway",
	} {
		status, stdout, stderr := cli(strings.Fields(args)...)
		first, _, _ := strings.Cut(stderr, "\n")
		if status != 2 || stdout != "" || first != want {
			t.Errorf("%s: exit %d, printed %q and %q", args, status, stdout, stderr)
		}
	}
}

func TestVersionSaysTheBuild(t *testing.T) {
	old := version
	defer func() { version = old }()
	for stamp, want := range map[string]string{"devel": "autark8s-dev devel (not a release)\n", "0.2.3-1.fc45": "autark8s-dev 0.2.3-1.fc45\n"} {
		version = stamp
		if status, stdout, stderr := cli("--version"); status != 0 || stdout != want || stderr != "" {
			t.Errorf("stamped %q: exit %d, printed %q and %q", stamp, status, stdout, stderr)
		}
	}
}
