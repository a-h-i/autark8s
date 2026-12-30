// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// loginEngine answers for one server and its namespace.
func loginEngine(t *testing.T, server protocol.Server, ns protocol.Namespace) {
	t.Helper()
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/namespaces/dev":
			_ = json.NewEncoder(w).Encode(ns)
		case r.URL.Path == "/v1/servers":
			_ = json.NewEncoder(w).Encode(protocol.ServerList{Servers: []protocol.Server{server}})
		default:
			_ = json.NewEncoder(w).Encode(server)
		}
	})
}

func webServer(files, address string, vm protocol.VMState) protocol.Server {
	s := protocol.Server{ID: "srv-7f3a", Files: files, VM: vm, Address: netip.MustParseAddr(address)}
	s.Name, s.Namespace = "web", "dev"
	return s
}

// fakeSSH puts a script named ssh first on PATH.
func fakeSSH(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func TestServerSSHRunsSSHAsRootWithTheServersOwnKnownHosts(t *testing.T) {
	const options = " -o GlobalKnownHostsFile=/dev/null -o UpdateHostKeys=no -o ControlMaster=no -o ControlPath=none"
	for _, c := range []struct {
		name, own string
		args      []string
		known     func(own, user string) string
		after     string
	}{
		{"first login", "", nil, func(own, _ string) string { return `"` + own + `"` }, ""},
		{"later", "key\n", nil, func(own, user string) string { return `"` + own + `" "` + user + `"` }, ""},
		{"a command", "", []string{"--", "ls", "-l", "/"}, func(own, _ string) string { return `"` + own + `"` }, " -- ls -l /"},
		{"an empty command", "", []string{"--"}, func(own, _ string) string { return `"` + own + `"` }, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, home := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			own := filepath.Join(dir, "known_hosts")
			if c.own != "" {
				if err := os.WriteFile(own, []byte(c.own), 0600); err != nil {
					t.Fatal(err)
				}
			}
			loginEngine(t, webServer(dir, "198.51.100.21", protocol.VMRunning), dev)
			fakeSSH(t, `echo "$@"; exit 3`)
			status, out, stderr := cli(append([]string{"server", "ssh", "web"}, c.args...)...)
			checking := "accept-new"
			if c.own != "" {
				checking = "yes"
			}
			want := "-o StrictHostKeyChecking=" + checking + options + " -o UserKnownHostsFile=" + c.known(own, filepath.Join(home, ".ssh", "known_hosts")) + " root@198.51.100.21" + c.after + "\n"
			if status != 3 || out != want || stderr != "" {
				t.Fatalf("exit %d, output %q, want %q, error %q", status, out, want, stderr)
			}
		})
	}
}

func TestServerSSHNamesTheNextCommandWhenNothingCanAnswer(t *testing.T) {
	down := dev
	down.NetworkExists = false
	for _, c := range []struct {
		name, state string
		vm          protocol.VMState
		ns          protocol.Namespace
		stderr      string
	}{
		{"stopped", "", protocol.VMStopped, dev, "server srv-7f3a is stopped: autark8s-dev server start srv-7f3a"},
		{"failed", "", protocol.VMFailed, dev, "server srv-7f3a failed: autark8s-dev server logs srv-7f3a"},
		{"starting", "", protocol.VMStarting, dev, "server srv-7f3a is starting: follow it with autark8s-dev server logs srv-7f3a -f"},
		{"stopping", "", protocol.VMStopping, dev, "server srv-7f3a is stopping: once it has stopped, autark8s-dev server start srv-7f3a"},
		{"a state not known", "", "paused", dev, "server srv-7f3a is paused: see autark8s-dev server show srv-7f3a"},
		{"being created", "creating", protocol.VMRunning, dev, "server srv-7f3a is being created. If interrupted: autark8s-dev server start srv-7f3a"},
		{"being removed", "removing", protocol.VMRunning, dev, "server srv-7f3a is being removed. If interrupted: autark8s-dev server rm srv-7f3a"},
		{"network down", "", protocol.VMRunning, down, "the network of namespace dev is down: autark8s-dev namespace up dev"},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := webServer(t.TempDir(), "198.51.100.21", c.vm)
			server.State = protocol.ServerState(c.state)
			loginEngine(t, server, c.ns)
			fakeSSH(t, `echo ran`)
			status, out, stderr := cli("server", "ssh", "web")
			if status != 1 || out != "" || stderr != "autark8s-dev: "+c.stderr+"\n" {
				t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
			}
		})
	}
}

func TestServerSSHTakesACommandOnlyAfterTheDashes(t *testing.T) {
	loginEngine(t, webServer(t.TempDir(), "198.51.100.21", protocol.VMRunning), dev)
	fakeSSH(t, `echo ran`)
	for _, args := range [][]string{{"server", "ssh"}, {"server", "ssh", "web", "ls"}, {"server", "ssh", "--", "web"}} {
		if status, out, stderr := cli(args...); status != 2 || out != "" || !strings.Contains(stderr, "wrong arguments for server ssh") {
			t.Fatalf("%v: exit %d, output %q, error %q", args, status, out, stderr)
		}
	}
}

func TestServerSSHEndsSSHWhenTheCommandIsSignalled(t *testing.T) {
	dir := t.TempDir()
	loginEngine(t, webServer(dir, "198.51.100.21", protocol.VMRunning), dev)
	started := filepath.Join(dir, "started")
	fakeSSH(t, `: >`+started+`; exec sleep 30`)
	ctx, cancel := context.WithCancelCause(t.Context())
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"server", "ssh", "web"}, os.Stdout, os.Stderr) }()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("ssh did not start")
		}
	}
	cancel(signalled{signal: syscall.SIGTERM})
	select {
	case status := <-done:
		if status != 143 {
			t.Fatalf("exit %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ssh still runs")
	}
}

func TestServerSSHSaysHowToForgetAKeyWhateverSSHSuggests(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(own, []byte("key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	loginEngine(t, webServer(dir, "198.51.100.21", protocol.VMRunning), dev)
	// Debian's and Ubuntu's ssh can suggest clearing the caller's file, which leaves the server's key in place.
	said := "  ssh-keygen -f '/home/me/.ssh/known_hosts' -R '198.51.100.21'\nHost key verification failed.\n"
	fakeSSH(t, `printf '%s' "`+said+`" >&2; exit 255`)
	status, out, stderr := cli("server", "ssh", "web")
	want := said + "autark8s-dev: if you expect the new key, as after a reinstall, forget the old one with: rm " + shellQuote(own) + "\n"
	if status != 255 || out != "" || stderr != want {
		t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
	}
}

func TestServerSSHTellsARefusedKeyFromOtherFailures(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(own, []byte("key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	loginEngine(t, webServer(dir, "198.51.100.21", protocol.VMRunning), dev)
	const refused = "Host key verification failed.\n"
	forget := "autark8s-dev: if you expect the new key, as after a reinstall, forget the old one with: rm " + shellQuote(own) + "\n"
	for _, c := range []struct {
		name, script string
		status       int
		ends         string
	}{
		{"refused after a long debug log", `printf '%05000d\n' 0 >&2; echo 'Host key verification failed.' >&2; exit 255`, 255, "0\n" + refused + forget},
		{"a remote git refused a key of its own", `echo 'Host key verification failed.' >&2; exit 128`, 128, refused},
		{"ssh was killed", `kill -KILL $$`, 1, "autark8s-dev: signal: killed\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeSSH(t, c.script)
			status, out, stderr := cli("server", "ssh", "web")
			if status != c.status || out != "" || !strings.HasSuffix(stderr, c.ends) {
				t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
			}
		})
	}
}

// loginServer is an SSH server that lets anyone in, shows the host key it is given, and answers who logged in to run what.
type loginServer struct {
	listener net.Listener
	key      chan ssh.Signer
}

func startLoginServer(t *testing.T) *loginServer {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	s := &loginServer{listener: listener, key: make(chan ssh.Signer, 1)}
	go func() {
		var key ssh.Signer
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			select {
			case key = <-s.key:
			default:
			}
			config := &ssh.ServerConfig{NoClientAuth: true}
			config.AddHostKey(key)
			answerLogin(conn, config)
		}
	}()
	return s
}

func answerLogin(conn net.Conn, config *ssh.ServerConfig) {
	defer conn.Close()
	server, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for request := range channels {
		channel, inner, err := request.Accept()
		if err != nil {
			return
		}
		for r := range inner {
			if r.Type != "exec" {
				_ = r.Reply(false, nil)
				continue
			}
			_ = r.Reply(true, nil)
			fmt.Fprintf(channel, "%s ran %s\n", server.User(), r.Payload[4:])
			_, _ = channel.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, 7))
			_ = channel.Close()
		}
	}
}

func hostKey(t *testing.T) ssh.Signer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// ssh runs this as its ProxyCommand, so the test's server answers as port 22 of any address.
func TestProxyToLoginServer(t *testing.T) {
	to := os.Getenv("AUTARK8S_TEST_PROXY")
	if to == "" {
		return
	}
	conn, err := net.Dial("tcp4", to)
	if err != nil {
		os.Exit(1)
	}
	go func() { _, _ = io.Copy(conn, os.Stdin) }()
	_, _ = io.Copy(os.Stdout, conn)
	os.Exit(0)
}

func TestServerSSHChecksHostKeys(t *testing.T) {
	client, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("there is no ssh client to check host keys with")
	}
	server := startLoginServer(t)
	const address = "198.51.100.21"
	// The folders' names hold what ssh would otherwise split or expand.
	files := filepath.Join(t.TempDir(), "server files %h")
	home := filepath.Join(t.TempDir(), "my home")
	for _, dir := range []string{files, filepath.Join(home, ".ssh")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	own, user := filepath.Join(files, "known_hosts"), filepath.Join(home, ".ssh", "known_hosts")
	// The line `autark8s host install` writes for a server on port 22: the address and the key, with no comment.
	line := func(key ssh.Signer) string {
		return address + " " + string(ssh.MarshalAuthorizedKey(key.PublicKey()))
	}
	first, second, stale := hostKey(t), hostKey(t), hostKey(t)
	trust := func(key ssh.Signer) {
		if err := os.WriteFile(user, []byte(line(key)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	loginEngine(t, webServer(files, address, protocol.VMRunning), dev)
	proxy := fmt.Sprintf("env AUTARK8S_TEST_PROXY=%s %s -test.run=^TestProxyToLoginServer$", server.listener.Addr(), os.Args[0])
	config := filepath.Join(t.TempDir(), "config")
	configure := func(lines string) {
		if err := os.WriteFile(config, []byte(lines), 0600); err != nil {
			t.Fatal(err)
		}
	}
	configure("")
	fakeSSH(t, fmt.Sprintf(`exec %s -F %s -o 'ProxyCommand=%s' -o PubkeyAuthentication=no -o BatchMode=yes "$@"`, client, config, proxy))
	clearing := "autark8s-dev: if you expect the new key, as after a reinstall, forget the old one with: rm " + shellQuote(own) + "\n"
	forget := func() {
		t.Helper()
		if out, err := exec.Command("sh", "-c", "rm "+shellQuote(own)).CombinedOutput(); err != nil {
			t.Fatalf("forgetting: %v: %s", err, out)
		}
	}
	login := func(step string, key ssh.Signer, accepted bool) {
		t.Helper()
		server.key <- key
		before, _ := os.ReadFile(user)
		status, out, stderr := cli("server", "ssh", "web", "--", "-n", "hello")
		if accepted && (status != 7 || out != "root ran -n hello\n") {
			t.Fatalf("%s: exit %d, output %q, error %q", step, status, out, stderr)
		}
		if !accepted && (status != 255 || out != "" || !strings.HasSuffix(stderr, clearing)) {
			t.Fatalf("%s: exit %d, output %q, error %q", step, status, out, stderr)
		}
		if after, _ := os.ReadFile(user); string(after) != string(before) {
			t.Fatalf("%s: the user's known_hosts changed to %q", step, after)
		}
	}
	trust(stale)
	login("the first, with an old server's key in the user's file", first, true)
	if raw, err := os.ReadFile(own); err != nil || string(raw) != line(first) {
		t.Fatalf("remembered %q: %v", raw, err)
	}
	login("the same key again", first, true)
	login("a key in neither file", second, false)
	trust(second)
	login("a key the user trusts", second, true)

	third := hostKey(t)
	login("another key in neither file", third, false)
	forget()
	login("after clearing", third, true)

	// A config that names the server otherwise finds no key, which is no first login.
	for _, lines := range []string{"Port 2222\n", "HostKeyAlias elsewhere\n"} {
		configure(lines)
		login("another key under "+lines, first, false)
		forget()
		login("a first login under "+lines, third, true)
		login("the same key again under "+lines, third, true)
		login("another key after it under "+lines, first, false)
		configure("")
		forget()
		login("back without "+lines, third, true)
	}
}
