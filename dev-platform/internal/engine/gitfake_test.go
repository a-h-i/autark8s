// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// fakeSoftServe is one Soft Serve's data, kept by its data folder as the real one keeps its database there, so a
// folder removed starts empty, and what its running container was started with.
type fakeSoftServe struct {
	// admins are the keys of SOFT_SERVE_INITIAL_ADMIN_KEYS at its first start.
	admins []string
	// users are each user's key; collaborators each repository's users and their levels.
	users         map[string]string
	collaborators map[string]map[string]string
	// anon and keyless are what its running container was started with; a new Soft Serve lets anyone read.
	anon    string
	keyless bool
	hostKey string
}

// fakeGit is Soft Serve as the engine drives it, over SSH as its admin: one per data folder, reached at the address
// its running container listens on.
type fakeGit struct {
	mu        sync.Mutex
	data      map[string]*fakeSoftServe
	listening map[netip.AddrPort]*fakeSoftServe
	units     map[string]netip.AddrPort
	// commands are the commands run, in order.
	commands []string
	// cutAfter, when above zero, counts down the commands still answered; the command it reaches zero on is cut off
	// before it runs, as by a dropped connection.
	cutAfter int
}

func newFakeGit() *fakeGit {
	return &fakeGit{data: map[string]*fakeSoftServe{}, listening: map[netip.AddrPort]*fakeSoftServe{}, units: map[string]netip.AddrPort{}}
}

// start runs a Soft Serve container: its data made on the first start, its host key read from the data folder.
func (g *fakeGit) start(unit string, ct Container) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	folder := ct.Mounts[0].Host
	env := map[string]string{}
	for _, variable := range ct.Env {
		name, value, _ := strings.Cut(variable, "=")
		env[name] = value
	}
	s, ok := g.data[folder]
	if _, err := os.Stat(filepath.Join(folder, "soft-serve.db")); err != nil {
		ok = false
		if err := os.WriteFile(filepath.Join(folder, "soft-serve.db"), nil, 0o600); err != nil {
			return err
		}
	}
	if !ok {
		s = &fakeSoftServe{users: map[string]string{}, collaborators: map[string]map[string]string{}}
		if env["SOFT_SERVE_INITIAL_ADMIN_KEYS"] != "" {
			s.admins = strings.Split(env["SOFT_SERVE_INITIAL_ADMIN_KEYS"], "\n")
		}
		g.data[folder] = s
	}
	s.anon, s.keyless = "read-only", true
	if level, ok := env["SOFT_SERVE_ANON_ACCESS"]; ok {
		s.anon = level
	}
	if keyless, ok := env["SOFT_SERVE_ALLOW_KEYLESS"]; ok {
		s.keyless = keyless == "true"
	}
	raw, err := os.ReadFile(filepath.Join(folder, gitHostKeyFile+".pub"))
	if err != nil {
		return err
	}
	s.hostKey = strings.TrimSpace(string(raw))
	at, err := netip.ParseAddrPort(env["SOFT_SERVE_SSH_LISTEN_ADDR"])
	if err != nil {
		return err
	}
	g.listening[at] = s
	g.units[unit] = at
	return nil
}

func (g *fakeGit) stop(unit string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if at, ok := g.units[unit]; ok {
		delete(g.listening, at)
		delete(g.units, unit)
	}
}

func (g *fakeGit) reboot() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.listening = map[netip.AddrPort]*fakeSoftServe{}
	g.units = map[string]netip.AddrPort{}
}

// words splits a command as Soft Serve's shell does, single quotes keeping spaces.
func words(command string) []string {
	var out []string
	var word strings.Builder
	quoted, any := false, false
	for _, r := range command {
		switch {
		case r == '\'':
			quoted, any = !quoted, true
		case r == ' ' && !quoted:
			if any {
				out = append(out, word.String())
			}
			word.Reset()
			any = false
		default:
			word.WriteRune(r)
			any = true
		}
	}
	if any {
		out = append(out, word.String())
	}
	return out
}

// run answers a command as Soft Serve does: it refuses what exists or is missing, as the real one does.
func (g *fakeGit) run(_ context.Context, server GitServer, command string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.listening[server.At]
	if !ok {
		return "", &protocol.Error{Code: protocol.CodeUnavailable, Message: fmt.Sprintf("the Git service on %s cannot be reached: connection refused", server.At)}
	}
	if authorizedKey(server.HostKey) != s.hostKey {
		return "", fmt.Errorf("ssh: host key mismatch")
	}
	if !slices.Contains(s.admins, authorizedKey(server.Admin.PublicKey())) {
		return "", fmt.Errorf("ssh: unable to authenticate")
	}
	if g.cutAfter > 0 {
		if g.cutAfter--; g.cutAfter == 0 {
			return "", &protocol.Error{Code: protocol.CodeUnavailable, Message: "the Git service: connection reset by peer"}
		}
	}
	g.commands = append(g.commands, command)
	refused := func(format string, args ...any) (string, error) {
		return "", &protocol.Error{Code: protocol.CodeInternal, Message: fmt.Sprintf("the Git service refused %q: Error: "+format, append([]any{command}, args...)...)}
	}
	w := words(command)
	switch {
	case slices.Equal(w, []string{"user", "list"}):
		return lined(append([]string{"admin"}, slices.Sorted(maps.Keys(s.users))...)), nil
	case len(w) == 3 && w[0] == "user" && w[1] == "info":
		key, ok := s.users[w[2]]
		if !ok {
			return refused("user not found")
		}
		return fmt.Sprintf("Username: %s\nAdmin: false\nPublic keys:\n  %s\n", w[2], key), nil
	case len(w) == 5 && w[0] == "user" && w[1] == "create" && w[3] == "-k":
		if _, ok := s.users[w[2]]; ok {
			return refused("user already exists")
		}
		if slices.Contains(slices.Collect(maps.Values(s.users)), w[4]) {
			return refused("duplicate key")
		}
		s.users[w[2]] = w[4]
		return "", nil
	case len(w) == 3 && w[0] == "user" && w[1] == "delete":
		if _, ok := s.users[w[2]]; !ok {
			return refused("user not found")
		}
		delete(s.users, w[2])
		for _, users := range s.collaborators {
			delete(users, w[2])
		}
		return "", nil
	case slices.Equal(w, []string{"repo", "list", "--all"}):
		return lined(slices.Sorted(maps.Keys(s.collaborators))), nil
	case len(w) == 4 && w[0] == "repo" && w[1] == "create" && w[3] == "-p":
		if _, ok := s.collaborators[w[2]]; ok {
			return refused("repository already exists")
		}
		s.collaborators[w[2]] = map[string]string{}
		return "", nil
	case len(w) == 3 && w[0] == "repo" && w[1] == "delete":
		if _, ok := s.collaborators[w[2]]; !ok {
			return refused("repository not found")
		}
		delete(s.collaborators, w[2])
		return "", nil
	case len(w) == 4 && w[0] == "repo" && w[1] == "collab" && w[2] == "list":
		users, ok := s.collaborators[w[3]]
		if !ok {
			return refused("repository not found")
		}
		return lined(slices.Sorted(maps.Keys(users))), nil
	case len(w) == 6 && w[0] == "repo" && w[1] == "collab" && w[2] == "add":
		users, ok := s.collaborators[w[3]]
		if _, known := s.users[w[4]]; !ok || !known {
			return refused("repository or user not found")
		}
		if _, ok := users[w[4]]; ok {
			return refused("collaborator already exists")
		}
		users[w[4]] = w[5]
		return "", nil
	case len(w) == 5 && w[0] == "repo" && w[1] == "collab" && w[2] == "remove":
		if _, ok := s.collaborators[w[3]][w[4]]; !ok {
			return refused("collaborator not found")
		}
		delete(s.collaborators[w[3]], w[4])
		return "", nil
	}
	return refused("unknown command")
}

func lined(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// level is what a client gets on a repository of the Soft Serve at an address: by its key, which may be empty for a
// client with none, as Soft Serve decides it. A missing repository, or no running service, gives no access.
func (g *fakeGit) level(at netip.AddrPort, key, repository string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.listening[at]
	if !ok {
		return "no-access"
	}
	if slices.Contains(s.admins, key) {
		return "admin-access"
	}
	if key == "" && !s.keyless {
		return "no-access"
	}
	users, exists := s.collaborators[repository]
	if !exists {
		return "no-access"
	}
	for user, held := range s.users {
		if held == key {
			if level, ok := users[user]; ok {
				return level
			}
		}
	}
	return s.anon
}

// canRead and canWrite say whether a client with a key, or none, clones and pushes a repository.
func (g *fakeGit) canRead(at netip.AddrPort, key, repository string) bool {
	return slices.Contains([]string{"read-only", "read-write", "admin-access"}, g.level(at, key, repository))
}

func (g *fakeGit) canWrite(at netip.AddrPort, key, repository string) bool {
	return slices.Contains([]string{"read-write", "admin-access"}, g.level(at, key, repository))
}

// repositories are the repositories the Soft Serve at an address holds.
func (g *fakeGit) repositories(at netip.AddrPort) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s, ok := g.listening[at]; ok {
		return slices.Sorted(maps.Keys(s.collaborators))
	}
	return nil
}

// pushed makes a repository as a push by a registered key does, without the engine.
func (g *fakeGit) pushed(at netip.AddrPort, repository string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.listening[at].collaborators[repository] = map[string]string{}
}

// cut has the command after the next n answered cut off.
func (g *fakeGit) cut(n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cutAfter = n + 1
}

// served is the host key the Soft Serve at an address shows.
func (g *fakeGit) served(at netip.AddrPort) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s, ok := g.listening[at]; ok {
		return s.hostKey
	}
	return ""
}
