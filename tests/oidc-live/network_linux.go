// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/tests/harness"
)

func (p *proof) wait(label string, limit, interval time.Duration, c harness.Command) {
	ctx, cancel := context.WithTimeout(p.ctx, limit)
	defer cancel()
	require(label, harness.Wait(ctx, interval, func(ctx context.Context) harness.Answer {
		return observe(p.runner.Run(ctx, c))
	}))
	fmt.Println("ok", label)
}

func (p *proof) answers() {
	p.wait("issuer answers", 90*time.Second, 500*time.Millisecond, harness.Command{Args: []string{"curl", "-sSf", "--max-time", "2", "-o", "/dev/null", issuer(a) + "/jwks"}})
}

func (p *proof) inside(args ...string) harness.Command {
	return harness.Command{Args: append([]string{"bash", "-c", `source "$0/tests/lib/inside.sh" && inside "$@"`, p.module, a}, args...)}
}

func (p *proof) endNetwork() {
	p.output("network holder killed and link removed", "bash", "-c", `source "$0/tests/lib/inside.sh" && end_network "$1"`, p.module, a)
}

func (p *proof) unit(kind string, up bool) {
	name := "autark8s-dev-" + kind + "-" + a + ".service"
	raw := p.output("read unit "+kind, "systemctl", "--user", "list-units", "--state=active", "--no-legend", "--plain", name)
	check(fmt.Sprintf("%s active=%t", kind, up), (strings.TrimSpace(raw) != "") == up)
}

func (p *proof) noListener() {
	raw := expect("read OIDC listeners", p.command(p.inside("ss", "-H", "-l", "-n", "-t", "src "+at)), 0, "")
	check("OIDC listener removed", strings.TrimSpace(raw) == "")
}

func (p *proof) gone(ns string, network bool) {
	unit := "autark8s-dev-oidc-" + ns
	units := p.output("read remaining units", "systemctl", "--user", "list-units", "--all", "--no-legend", unit+".service")
	containers := p.output("read remaining containers", "podman", "ps", "-a", "--format", "{{.Names}}", "--filter", "name=^"+unit+"$")
	folder := p.record + "/services/" + ns
	if network {
		folder += "/oidc"
		p.noListener()
	} else {
		units += p.output("read remaining network holders", "systemctl", "--user", "list-units", "--all", "--no-legend", "autark8s-dev-net-"+ns+".service")
	}
	_, err := os.Lstat(folder)
	check(ns+" service files gone", os.IsNotExist(err))
	check(ns+" units gone", strings.TrimSpace(units) == "")
	check(ns+" container gone", strings.TrimSpace(containers) == "")
}

func (p *proof) resolves(present bool) {
	r := p.command(harness.Command{Args: []string{"resolvectl", "query", "--cache=no", "--legend=no", host(a)}})
	if present {
		f := strings.Fields(expect("resolve issuer", r, 0, ""))
		check("issuer resolves to gateway", len(f) > 1 && f[1] == gateway)
		return
	}
	check("expected a negative DNS answer for removed issuer", removedName(r, host(a)))
}

func (p *proof) certificate() string {
	root, err := os.ReadFile(p.work + "/root.pem")
	require("read root", err)
	pool := x509.NewCertPool()
	check("valid CA", pool.AppendCertsFromPEM(root))
	d := tls.Dialer{Config: &tls.Config{ServerName: host(a), RootCAs: pool}}
	ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()
	conn, err := d.DialContext(ctx, "tcp", at)
	if err != nil {
		require("save TLS failure", os.WriteFile(p.logs+"/tls-error", []byte(err.Error()+"\n"), 0600))
		require("TLS connection to issuer", fmt.Errorf("%T (see tls-error)", err))
	}
	fmt.Println("ok TLS chain verifies with service root")
	defer conn.Close()
	chain := conn.(*tls.Conn).ConnectionState().PeerCertificates
	check("three certificates served", len(chain) == 3)
	leaf := chain[0]
	check("certificate for issuer alone", len(leaf.DNSNames) == 1 && leaf.DNSNames[0] == host(a) && len(leaf.IPAddresses)+len(leaf.EmailAddresses)+len(leaf.URIs) == 0)
	return leaf.SerialNumber.String()
}

func discovery(raw string) bool {
	var doc struct{ Issuer string }
	return json.Unmarshal([]byte(raw), &doc) == nil && doc.Issuer == issuer(a)
}

func (p *proof) discovery() {
	raw := p.output("read discovery with system trust", "curl", "-sSf", "--max-time", "10", issuer(a)+"/.well-known/openid-configuration")
	check("workstation discovery issuer", discovery(raw))
}

func inspectIssuer() harness.Command {
	return harness.Command{Args: []string{"podman", "container", "inspect", "--format", "{{.State.Pid}}", "autark8s-dev-oidc-" + a}}
}

func validPID(pid string) bool {
	return pid != "" && pid[0] != '0' && strings.Trim(pid, "0123456789") == ""
}

func (p *proof) pid() string {
	pid := strings.TrimSpace(expect("issuer PID", p.command(inspectIssuer()), 0, ""))
	check("issuer process exists", validPID(pid))
	return pid
}

func (p *proof) waitForReplacement(before string) error {
	ctx, cancel := context.WithTimeout(p.ctx, 90*time.Second)
	defer cancel()
	return harness.Wait(ctx, 250*time.Millisecond, func(ctx context.Context) harness.Answer {
		r := p.runner.Run(ctx, inspectIssuer())
		if answer := observe(r); answer.Err() != nil {
			return answer
		}
		pid := strings.TrimSpace(r.Stdout)
		if !validPID(pid) || pid == before {
			return harness.No("waiting for a new issuer PID")
		}
		return harness.Yes()
	})
}

func (p *proof) restarts() {
	before := p.pid()
	p.output("kill mock server", "podman", "kill", "--signal=KILL", "autark8s-dev-oidc-"+a)
	require("new process after kill", p.waitForReplacement(before))
	p.sameAfter("after systemd restart")
	p.endNetwork()
	p.unit("oidc", false)
	p.cli("namespace", "up", a)
	p.sameAfter("after network replacement")
	serial, before := p.certificate(), p.pid()
	p.start()
	check("repeated start keeps certificate and process", p.certificate() == serial && p.pid() == before)
	require("stop engine", p.engine.Stop())
	p.output("forget certificates", "python3", "-c", `import sqlite3,sys
c=sqlite3.connect(sys.argv[1])
deleted=c.execute("DELETE FROM certificates").rowcount
if deleted<1: sys.exit("no certificate to remove")
c.commit()`, p.record+"/engine.db")
	p.start()
	check("new certificate", p.certificate() != serial)
	p.sameAfter("with a fresh certificate")
}

var vswitch = []string{"vswitch", "create", "--namespace", a, "--vlan", "4000", "--gateway", "10.99.0.1/24", "--json"}

// Install the fault once while the original request is rebuilding the network.
func (p *proof) blocked(ports string, args ...string) (harness.Result, time.Duration) {
	p.endNetwork()
	command := p.cliCommand(args...)
	ctx, cancel := context.WithTimeout(p.ctx, 2*time.Minute)
	defer cancel()
	start := time.Now()
	child, err := p.runner.Start(ctx, command)
	require("start request", err)
	defer child.Stop()
	p.wait("replacement network present", 20*time.Second, 50*time.Millisecond, p.inside("true"))
	rule := "add table ip silence; add chain ip silence input { type filter hook input priority -300; }; add rule ip silence input tcp dport { " + ports + " } drop"
	expect("drop service connections", p.command(p.inside("nft", rule)), 0, "")
	rules := expect("read fault", p.command(p.inside("nft", "list", "table", "ip", "silence")), 0, "")
	check("drop active during request", child.Running() && strings.Contains(rules, "drop"))
	result := child.Wait()
	return result, time.Since(start)
}

func (p *proof) unsilence() {
	expect("remove port block", p.command(p.inside("nft", "delete", "table", "ip", "silence")), 0, "")
}

func (p *proof) timeouts() {
	for _, kind := range []string{"git", "s3"} {
		p.cli("service", "start", kind, "--namespace", a)
	}
	previous, err := p.engine.Log()
	require("read previous engine log", err)
	r, elapsed := p.blocked("2222,8443,9000,8444", vswitch...)
	p.unit("oidc", false)
	log, err := p.engine.Log()
	require("read engine log", err)
	require("vSwitch request", timeoutEvidence(r, elapsed, p.service("oidc").State, strings.TrimPrefix(log, previous)))
	p.unsilence()
	p.start()
	p.sameAfter("after timed-out start")
	var sw struct{ ID string }
	check("retry creates vSwitch", json.Unmarshal([]byte(p.cli(vswitch...)), &sw) == nil && sw.ID != "")
	p.cli("vswitch", "rm", sw.ID)
	r, _ = p.blocked("2222", "namespace", "up", a, "--json")
	require("Git warning", warning(expect("namespace up succeeds", r, 0, "")))
	check("Git listed as failed", p.service("git").State == "failed")
	p.sameAfter("beside a failed Git service")
	p.unsilence()
	p.cli("service", "start", "git", "--namespace", a)
	for _, kind := range []string{"git", "s3"} {
		p.cli("service", "rm", kind, "--namespace", a)
	}
}

func (p *proof) serverReads() {
	key := p.work + "/id_ed25519"
	raw := p.cli("server", "create", "--namespace", a, "--name", "oidc-live", "--image", p.image, "--description", p.description, "--address", server, "--ssh-key", key+".pub", "--json")
	var vm struct{ ID string }
	check("server created", json.Unmarshal([]byte(raw), &vm) == nil && vm.ID != "")
	require("record server for cleanup", os.WriteFile(p.work+"/server", []byte(vm.ID), 0600))
	ssh := func(remote string) harness.Command {
		return harness.Command{Args: []string{"ssh", "-F", "/dev/null", "-i", key, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "StrictHostKeyChecking=accept-new", "-o", "UserKnownHostsFile=" + p.work + "/known_hosts", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "root@" + server, remote}}
	}
	p.wait("server answers SSH", 4*time.Minute, 3*time.Second, ssh("true"))
	root, err := os.ReadFile(p.work + "/root.pem")
	require("read root", err)
	upload := ssh("cat >/root/root.pem")
	upload.Input = string(root)
	expect("install root in server", p.command(upload), 0, "")
	remote := ssh("curl -sSf --max-time 10 --cacert /root/root.pem " + issuer(a) + "/.well-known/openid-configuration")
	check("server discovery issuer", discovery(expect("server reads discovery", p.command(remote), 0, "")))
	p.cli("server", "rm", vm.ID)
	require("forget removed server", os.Remove(p.work+"/server"))
	p.answers()
}
