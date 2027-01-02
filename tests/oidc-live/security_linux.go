// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/tests/harness"
)

func (p *proof) recordedKey(ns string) string {
	c := harness.Command{Sensitive: true, Args: []string{"python3", "-c", `import sqlite3,sys
c=sqlite3.connect("file:"+sys.argv[1]+"?mode=ro",uri=True)
print(c.execute("SELECT secret FROM services WHERE namespace=? AND kind='oidc'",(sys.argv[2],)).fetchone()[0])`, p.record + "/engine.db", ns}}
	return strings.TrimSpace(expect("read signing record for "+ns, p.command(c), 0, ""))
}

func (p *proof) signingKey(ns string) string {
	encoded := p.recordedKey(ns)
	der := expect("decode recorded key", p.command(harness.Command{Sensitive: true, Args: []string{"base64", "-d"}, Input: encoded}), 0, "")
	public := expect("derive recorded public key", p.command(harness.Command{Sensitive: true, Args: []string{"openssl", "pkey", "-inform", "DER", "-pubout"}, Input: der}), 0, "")
	shown := expect("read issuer key", p.helper("key", issuer(ns)), 0, "")
	check(ns+" signs with the recorded key", public != "" && shown == public)
	return public
}

func (p *proof) observer(folder string, args ...string) harness.Command {
	command := []string{"podman", "run", "--rm", "--name", p.observerName, p.cgroup, "--network=host", "--user=4242:4242", "--cap-drop=all", "--pull=never", "--security-opt=label=disable",
		"--volume=" + p.work + "/s3helper:/s3helper:ro", "--volume=" + folder + ":/seen:ro", "--entrypoint=/s3helper", p.dnsImage}
	return harness.Command{Args: append(command, args...)}
}

func (p *proof) ports() []string {
	raw := expect("read gateway ports", p.command(p.observer(p.work, "ports", gateway)), 0, "")
	return strings.Fields(raw)
}

func (p *proof) otherUser(before []string) {
	check("only ACME and OIDC added ports", gatewayPorts(before, p.ports()))
	pid := p.pid()
	raw := expect("read listening sockets", p.command(p.inside("ss", "-H", "-l", "-n", "-t", "-u", "-p")), 0, "")
	var listeners []string
	for line := range strings.SplitSeq(raw, "\n") {
		if strings.Contains(line, "pid="+pid+",") {
			f := strings.Fields(line)
			check("read socket address", len(f) >= 5)
			listeners = append(listeners, f[0]+" "+f[4])
		}
	}
	check("issuer listens on its gateway alone", len(listeners) == 1 && (listeners[0] == "tcp "+at || listeners[0] == "tcp [::ffff:"+gateway+"]:8444"))
	http := p.command(harness.Command{Args: []string{"curl", "-sSf", "--max-time", "5", "http://" + at + "/default/jwks"}})
	check("plain HTTP rejected", plainHTTPRefused(http))
	expect("cannot bind gateway", p.command(p.observer(p.work, "bind", at)), 1, "cannot assign requested address")
	p.listener()
	etc := p.record + "/services/" + a + "/oidc/etc"
	p.output("owner reads configuration", p.work+"/s3helper", "read", etc)
	for _, dir := range []string{etc, p.record} {
		expect("other user cannot read "+filepath.Base(dir), p.command(p.observer(dir, "read", "/seen")), 1, "permission denied")
	}
	for _, file := range []string{"environ", "maps", "root/etc"} {
		r := p.command(p.observer("/proc/"+pid, "read-process", "/seen", file))
		check("observer sees issuer PID before reading "+file, strings.HasPrefix(r.Stdout, "pid "+pid+"\n"))
		expect("other user cannot read process "+file, r, 1, "/seen/"+file+": permission denied")
	}
	p.noSecrets(etc, pid)
}

func (p *proof) listener() {
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	defer cancel()
	child, err := p.runner.Start(ctx, p.observer(p.work, "take", "12", at, "0.0.0.0:8444"))
	require("start observer", err)
	defer child.Stop()
	require("observer readiness", child.Ready(ctx, 50*time.Millisecond, func(out string) harness.Answer {
		if strings.Contains(out, "listening on "+at+"\n") && strings.Contains(out, "listening on 0.0.0.0:8444\n") {
			return harness.Yes()
		}
		return harness.No("waiting for both listeners")
	}))
	for range 20 {
		r := p.runner.Run(ctx, harness.Command{Args: []string{"curl", "-sSf", "--max-time", "2", "-o", "/dev/null", issuer(a) + "/jwks"}})
		require("issuer client", r.Expect(0, ""))
		check("listener still running", child.Running())
	}
	dial := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dial.DialContext(ctx, "tcp4", "127.0.0.1:8444")
	require("loopback control", err)
	conn.Close()
	require("connection count", connections(expect("observer finished", child.Wait(), 0, "")))
}

func unavailableProcess(err error) bool {
	return os.IsPermission(err) || os.IsNotExist(err) || errors.Is(err, syscall.ESRCH)
}

func (p *proof) noSecrets(etc, pid string) {
	data, err := os.ReadFile(etc + "/config.json")
	require("read issuer config", err)
	var config struct {
		TokenProvider struct{ KeyProvider struct{ InitialKeys string } }
		HTTPServer    struct {
			SSL struct{ KeystorePassword string }
		}
	}
	check("parse issuer config", json.Unmarshal(data, &config) == nil)
	var key map[string]string
	check("parse signing key", json.Unmarshal([]byte(config.TokenProvider.KeyProvider.InitialKeys), &key) == nil)
	parts := []string{key["d"], key["p"], key["q"], key["dp"], key["dq"], key["qi"], config.HTTPServer.SSL.KeystorePassword, p.recordedKey(a)}
	for _, part := range parts {
		check("secret available for comparison", len(part) >= 32)
	}
	scan := func(label string, c harness.Command) {
		c.Sensitive = true
		raw := expect("read "+label, p.command(c), 0, "")
		require(label, clean(raw, parts))
	}
	for _, args := range [][]string{{"service", "show", "oidc", "--namespace", a}, {"service", "ls"}, {"user", "ls", "--namespace", a}} {
		scan(args[0]+" "+args[1], p.cliCommand(args...))
		scan(args[0]+" "+args[1]+" JSON", p.cliCommand(append(args, "--json")...))
	}
	scan("journal", harness.Command{Args: []string{"journalctl", "--user", "--no-pager", "-o", "cat", "--since", p.began}})
	scan("container", harness.Command{Args: []string{"podman", "container", "inspect", "autark8s-dev-oidc-" + a}})
	scan("unit", harness.Command{Args: []string{"systemctl", "--user", "show", "autark8s-dev-oidc-" + a + ".service"}})
	paths, err := filepath.Glob("/proc/[0-9]*/cmdline")
	require("list process arguments", err)
	seen := false
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if unavailableProcess(err) {
			continue
		}
		require("read visible process arguments", err)
		if len(raw) > 0 {
			require("process arguments", clean(string(raw), parts))
			seen = true
		}
	}
	check("read visible process arguments", seen)
	environ, err := os.ReadFile("/proc/" + pid + "/environ")
	require("read issuer environment", err)
	require("issuer environment", clean(string(environ), parts))
	log, err := p.engine.Log()
	require("read engine log", err)
	require("engine log", clean(log, parts))
	fmt.Println("ok no signing key or password exposed")
}

func plainHTTPRefused(http harness.Result) bool {
	return http.Expect(52, "Empty reply") == nil || http.Expect(56, "Connection reset") == nil ||
		http.Expect(22, "400") == nil || http.Expect(1, "Received HTTP/0.9") == nil
}
