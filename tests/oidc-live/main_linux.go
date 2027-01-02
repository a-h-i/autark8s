// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/tests/devplatform"
	"github.com/a-h-i/autark8s/tests/harness"
)

const (
	a       = "oidc-live-a"
	b       = "oidc-live-b"
	gateway = "198.51.100.1"
	at      = gateway + ":8444"
	server  = "198.51.100.10"
)

type config struct {
	engineConfig                                              devplatform.EngineConfig
	logs, work, record, cliBin, module                        string
	observerName, dnsImage, began, anchor, image, description string
}

func readConfig(lookup func(string) (string, bool)) (config, error) {
	var c config
	var state, activate string
	for _, field := range []struct {
		name string
		dest *string
	}{
		{"engine_socket", &c.engineConfig.Socket}, {"engined", &c.engineConfig.Executable}, {"group", &c.engineConfig.Group},
		{"activate", &activate}, {"state", &state}, {"logs", &c.logs}, {"module", &c.module}, {"cli_bin", &c.cliBin},
		{"observer", &c.observerName}, {"dns_image", &c.dnsImage}, {"began", &c.began}, {"anchor", &c.anchor},
		{"image", &c.image}, {"server_description", &c.description},
	} {
		v, ok := lookup(field.name)
		if !ok || (v == "" && field.name != "activate") {
			return config{}, errors.New("missing " + field.name)
		}
		*field.dest = v
	}
	if activate != "" && activate != "--now" {
		return config{}, errors.New("activate must be --now or empty")
	}
	c.engineConfig.ActivateNow = activate == "--now"
	c.engineConfig.StateHome = filepath.Join(state, "state")
	c.work = filepath.Join(state, "work")
	c.record = filepath.Join(c.engineConfig.StateHome, "autark8s-dev")
	return c, nil
}

type proof struct {
	ctx    context.Context
	runner harness.Runner
	engine *devplatform.Engine
	config
	cgroup string
}

func issuer(ns string) string { return "https://" + host(ns) + ":8444/default" }
func host(ns string) string {
	return "oidc." + ns + ".u" + strconv.Itoa(os.Getuid()) + ".autark8s.internal"
}

func main() {
	if len(os.Args) != 2 || !validMode(os.Args[1]) || os.Geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "use dev-platform/tests/oidc-live/run under the live lock")
		os.Exit(2)
	}
	cfg, err := readConfig(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := run(os.Args[1], cfg); err != nil {
		fmt.Println("FAIL", err)
		os.Exit(1)
	}
}

func run(mode string, cfg config) (err error) {
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	limit := time.Hour
	if mode == "cleanup" {
		limit = 4 * time.Minute
	}
	ctx, cancel := context.WithTimeout(signals, limit)
	defer cancel()
	runner := harness.Runner{Logs: cfg.logs}
	p := proof{config: cfg, ctx: ctx, runner: runner, engine: devplatform.NewEngine(runner, cfg.engineConfig)}
	defer func() {
		if v := recover(); v != nil {
			f, ok := v.(failure)
			if !ok {
				panic(v)
			}
			err = f.err
		}
		err = errors.Join(err, p.engine.Stop(), ctx.Err())
	}()
	if mode == "cleanup" {
		return p.cleanup()
	}
	p.prove()
	return nil
}

// Abort the proof at the first failed prerequisite, unwinding its children before shell cleanup.
type failure struct{ err error }

func require(label string, err error) {
	if err != nil {
		panic(failure{fmt.Errorf("%s: %w", label, err)})
	}
}

func check(label string, ok bool) {
	if !ok {
		panic(failure{errors.New(label)})
	}
	fmt.Println("ok", label)
}

func (p *proof) cleanup() error {
	var failures []error
	remove := func(args ...string) {
		if err := p.engine.Keep(p.ctx); err != nil {
			failures = append(failures, err)
			return
		}
		result := p.command(harness.Command{Args: append([]string{p.cliBin}, args...)})
		if err := result.Expect(0, ""); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", strings.Join(args, " "), err))
		}
	}
	if _, err := os.Stat(p.record); err == nil {
		for _, ns := range []string{a, b} {
			remove("namespace", "rm", ns)
		}
	} else if !os.IsNotExist(err) {
		failures = append(failures, err)
	}
	if _, err := os.Stat(p.anchor); err == nil {
		remove("ca", "rm")
	} else if !os.IsNotExist(err) {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func (p *proof) command(c harness.Command) harness.Result {
	ctx, cancel := context.WithTimeout(p.ctx, 3*time.Minute)
	defer cancel()
	return p.runner.Run(ctx, c)
}

func expect(label string, r harness.Result, status int, reason string) string {
	require(label+" ("+filepath.Base(r.Log)+")", r.Expect(status, reason))
	fmt.Println("ok", label, filepath.Base(r.Log))
	return r.Stdout
}

func (p *proof) output(label string, args ...string) string {
	return expect(label, p.command(harness.Command{Args: args}), 0, "")
}

func (p *proof) cliCommand(args ...string) harness.Command {
	require("start engine", p.engine.Keep(p.ctx))
	return harness.Command{Args: append([]string{p.cliBin}, args...)}
}

func (p *proof) cli(args ...string) string {
	limit := 3 * time.Minute
	switch {
	case args[0] == "server" && args[1] == "create":
		limit = 31 * time.Minute
	case args[1] == "start" || args[1] == "rm":
		limit = 11 * time.Minute
	}
	cmd := p.cliCommand(args...)
	ctx, cancel := context.WithTimeout(p.ctx, limit)
	defer cancel()
	return expect(strings.Join(args[:2], " "), p.runner.Run(ctx, cmd), 0, "")
}

func (p *proof) refuse(reason string, args ...string) {
	expect(strings.Join(args[:2], " ")+" refused", p.command(p.cliCommand(args...)), 1, reason)
}

func (p *proof) helper(args ...string) harness.Result {
	return p.command(harness.Command{Args: append([]string{filepath.Join(p.work, "oidchelper")}, args...), Sensitive: args[0] == "signin" || args[0] == "wrong-verifier"})
}

func (p *proof) signIn(user string) string {
	raw := expect(user+" signs in", p.helper("signin", issuer(a), user), 0, "")
	token, err := claims(raw, user)
	require("ID token claims", err)
	return token
}

func (p *proof) noToken(ns, user string) {
	expect(user+" gets no token in "+ns, p.helper("signin", issuer(ns), user), 1, "/token answered 500")
}

func (p *proof) verify() {
	expect("old token still verifies", p.helper("verify", issuer(a), p.work+"/before.token"), 0, "")
}

func (p *proof) users(ns string, want ...string) {
	var list struct{ Users []struct{ Name string } }
	check("read users", json.Unmarshal([]byte(p.cli("user", "ls", "--namespace", ns, "--json")), &list) == nil)
	var got []string
	for _, u := range list.Users {
		got = append(got, u.Name)
	}
	check(ns+" lists the expected users", list.Users != nil && slices.Equal(got, want))
}

type service struct{ State, Issuer, Root string }

func (p *proof) service(kind string) service {
	var s service
	raw := p.cli("service", "show", kind, "--namespace", a, "--json")
	check("read "+kind+" service", json.Unmarshal([]byte(raw), &s) == nil && s.State != "")
	return s
}

func (p *proof) sameAfter(label string) {
	fmt.Println(label)
	p.answers()
	p.signingKey(a)
	p.verify()
	p.signIn("alice")
	p.noToken(a, "mallory")
}

func (p *proof) prove() {
	p.cgroup = strings.TrimSpace(p.output("read observer scope flag", filepath.Join(p.module, "..", "scripts", "test-slice"), "--container", "podman"))
	check("observer stays in scope", p.cgroup != "")
	p.cli("namespace", "create", a, "--gateway", gateway+"/24")
	p.cli("namespace", "create", b, "--gateway", "203.0.113.1/24")
	for _, kind := range []string{"oidc", "acme"} {
		p.refuse("has no "+strings.ToUpper(kind)+" service", "service", "show", kind, "--namespace", a)
	}
	p.refuse("service start oidc --namespace "+a, "user", "add", "alice", "--namespace", a)
	before := p.ports()
	start := p.cli("service", "start", "oidc", "--namespace", a)
	check("ACME created on demand", strings.Contains(start, "had no acme service: this start made it too"))
	p.unit("acme", true)
	s := p.service("oidc")
	check("issuer URL and running state", s.Issuer == issuer(a) && s.State == "running")
	p.resolves(true)
	root := p.cli("ca", "show")
	check("service root matches CA", strings.TrimSpace(s.Root) == strings.TrimSpace(root))
	require("save root", os.WriteFile(p.work+"/root.pem", []byte(root), 0600))
	p.certificate()
	p.discovery()
	p.signingKey(a)
	p.noToken(a, "alice")

	p.cli("user", "add", "alice", "--namespace", a, "--role", "developer", "--role", "admin", "--email", "alice@example.com")
	p.cli("user", "add", "bob", "--namespace", a, "--role", "developer")
	p.cli("user", "add", "carol", "--namespace", a)
	p.users(a, "alice", "bob", "carol")
	require("save token", os.WriteFile(p.work+"/before.token", []byte(p.signIn("alice")), 0600))
	p.signIn("bob")
	p.signIn("carol")
	expect("wrong verifier refused", p.helper("wrong-verifier", issuer(a), "alice"), 1, "/token answered 400")
	p.noToken(a, "mallory")
	p.noToken(a, "ALICE")
	expect("other grants refused", p.helper("grants", issuer(a), "alice"), 0, "")
	p.cli("user", "add", "dave", "--namespace", a, "--role", "viewer")
	p.signIn("dave")
	p.verify()
	p.refuse("user rm dave --namespace "+a, "user", "add", "dave", "--namespace", a, "--role", "admin")
	p.cli("user", "rm", "dave", "--namespace", a)
	p.noToken(a, "dave")
	p.cli("service", "stop", "oidc", "--namespace", a)
	p.noListener()
	p.cli("user", "add", "erin", "--namespace", a)
	p.cli("user", "rm", "bob", "--namespace", a)
	p.start()
	p.signIn("erin")
	p.noToken(a, "bob")
	p.sameAfter("after service restart")

	p.otherUser(before)
	p.restarts()
	p.timeouts()
	p.cli("zone", "add", "aaa", "--namespace", a)
	check("zone keeps issuer", p.service("oidc").Issuer == issuer(a))
	p.refuse("names the namespace's oidc service", "zone", "add", "oidc", "--namespace", a)
	p.resolves(true)
	p.cli("zone", "rm", "aaa", "--namespace", a)
	p.cli("service", "rm", "acme", "--namespace", a)
	p.sameAfter("without ACME")

	p.cli("service", "start", "oidc", "--namespace", b)
	p.users(b)
	keyB := p.signingKey(b)
	keyA := p.signingKey(a)
	check("different namespaces use different keys", keyA != keyB)
	p.noToken(b, "alice")
	p.rejectOldToken(b)
	p.cli("service", "rm", "oidc", "--namespace", a)
	p.gone(a, true)
	p.resolves(false)
	p.start()
	p.answers()
	p.users(a)
	check("new service uses a fresh key", p.signingKey(a) != keyA)
	p.rejectOldToken(a)
	p.serverReads()
	for _, ns := range []string{a, b} {
		p.cli("namespace", "rm", ns)
		p.gone(ns, false)
		if ns == a {
			expect("second namespace still answers", p.helper("key", issuer(b)), 0, "")
		}
	}
	p.cli("ca", "rm")
}

func (p *proof) start() { p.cli("service", "start", "oidc", "--namespace", a) }
func (p *proof) rejectOldToken(ns string) {
	expect("old token rejected by "+ns, p.helper("verify", issuer(ns), p.work+"/before.token"), 1, "verification error")
}
