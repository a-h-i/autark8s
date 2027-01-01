// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package gitrepo

import (
	"context"
	"crypto/ed25519"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

//go:embed known_hosts.github
var gitHubKnownHosts string

// GitHubLines are the known_hosts lines of GitHub's host keys that this release ships.
func GitHubLines() []string {
	return slices.DeleteFunc(strings.Split(strings.TrimSpace(gitHubKnownHosts), "\n"), func(l string) bool { return strings.HasPrefix(l, "#") })
}

// fluxKeyTypes are the host key types the SSH library of every Flux the platform has shipped reads. One line of another
// type makes Flux refuse all of known_hosts.
var fluxKeyTypes = []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSA}

// Key is an SSH host key.
type Key struct{ ssh.PublicKey }

func (k Key) String() string { return k.Type() + " " + ssh.FingerprintSHA256(k.PublicKey) }

// text is the key as a known_hosts line and an authorized_keys line hold it: its type, then its base64.
func (k Key) text() string { return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k.PublicKey))) }

func parseKey(text string) (Key, error) {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(text))
	return Key{key}, err
}

func has(keys []Key, k Key) bool {
	return slices.ContainsFunc(keys, func(o Key) bool { return o.text() == k.text() })
}

// KeysFor are the keys that lines, in the known_hosts format, hold for the repository's host, as Flux reads them.
func KeysFor(u URL, lines []string) ([]Key, error) {
	var keys []Key
	for i, line := range lines {
		found, err := keysOf(u, line)
		if err != nil {
			return nil, fmt.Errorf("known_hosts line %d: %w", i+1, err)
		}
		keys = append(keys, found...)
	}
	return keys, nil
}

// KnownHost is one known_hosts line: the marker and host names as written, and the key.
type KnownHost struct {
	Names string
	Key   Key
}

func (h KnownHost) String() string { return h.Names + " " + h.Key.String() }

// KnownHosts are the entries of known_hosts lines, whatever host they are for.
func KnownHosts(lines []string) ([]KnownHost, error) {
	var hosts []KnownHost
	for i, line := range lines {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		marker, names, key, _, _, err := ssh.ParseKnownHosts([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("known_hosts line %d: %w", i+1, err)
		}
		name := strings.Join(names, ",")
		if marker != "" {
			name = "@" + marker + " " + name
		}
		hosts = append(hosts, KnownHost{name, Key{key}})
	}
	return hosts, nil
}

// keysOf are the keys one known_hosts line holds for the repository's host: none or one.
func keysOf(u URL, line string) ([]Key, error) {
	if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
		return nil, nil
	}
	if strings.Contains(line, "\n") {
		return nil, errors.New("it is more than one line")
	}
	file, err := os.CreateTemp("", "autark8s-known-hosts-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(line + "\n")
	if err = errors.Join(err, file.Close()); err != nil {
		return nil, err
	}
	check, err := knownhosts.New(file.Name())
	if err != nil {
		return nil, errors.New("it is not <host> <key type> <key>")
	}
	// A key no line holds: the refusal lists the keys the host should have.
	stranger, err := ssh.NewPublicKey(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)))
	if err != nil {
		return nil, err
	}
	var refused *knownhosts.KeyError
	if err := check(u.address(), &net.TCPAddr{IP: net.IPv4zero, Port: 22}, stranger); !errors.As(err, &refused) {
		return nil, err
	}
	var keys []Key
	for _, w := range refused.Want {
		keys = append(keys, Key{w.Key})
	}
	return keys, nil
}

// ErrNoKeys says that known_hosts has no key of the repository's host.
var ErrNoKeys = errors.New("no host key")

// FluxLines are the known_hosts lines Flux checks the repository's host with: lines, with GitHub's keys from this release
// when the repository is on GitHub and lines has none for it. Over HTTPS there are none. It fails with ErrNoKeys when
// another host has no key.
func FluxLines(u URL, lines []string) ([]string, error) {
	if !u.SSH {
		return nil, nil
	}
	for i, line := range lines {
		if err := fluxReads(line); err != nil {
			return nil, fmt.Errorf("known_hosts line %d: %w", i+1, err)
		}
	}
	keys, err := KeysFor(u, lines)
	switch {
	case err != nil:
		return nil, err
	case len(keys) > 0:
		return lines, nil
	case u.IsGitHub():
		return append(slices.Clone(lines), GitHubLines()...), nil
	}
	return nil, fmt.Errorf("%w for %s", ErrNoKeys, u.KnownHostsName())
}

// fluxReads fails when the known_hosts line holds a key of a type Flux can't read.
func fluxReads(line string) error {
	fields := strings.Fields(line)
	if len(fields) > 0 && strings.HasPrefix(fields[0], "@") {
		fields = fields[1:]
	}
	if len(fields) < 3 || strings.HasPrefix(fields[0], "#") || slices.Contains(fluxKeyTypes, fields[1]) {
		return nil
	}
	return fmt.Errorf("Flux can't read a key of the type %s: take the line out", fields[1])
}

// FetchKeys asks for the host's keys of the types Flux reads: GitHub's from its API over HTTPS, any other's from the host itself with ssh-keyscan,
// which proves nothing about who answered.
func FetchKeys(ctx context.Context, env tool.Env, github release.GitHub, u URL) ([]Key, error) {
	var texts []string
	if u.IsGitHub() {
		listed, err := github.HostKeys(ctx)
		if err != nil {
			return nil, err
		}
		texts = listed
	} else {
		out, err := env.Output(ctx, nil, "ssh-keyscan", "-T", "10", "-p", u.port(), "--", strings.Trim(u.Host, "[]"))
		if err != nil {
			return nil, fmt.Errorf("no host key from %s: %w", u.KnownHostsName(), err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			if _, key, ok := strings.Cut(line, " "); ok && !strings.HasPrefix(line, "#") {
				texts = append(texts, key)
			}
		}
	}
	var keys []Key
	for _, text := range texts {
		if kind, _, _ := strings.Cut(text, " "); !slices.Contains(fluxKeyTypes, kind) {
			continue
		}
		key, err := parseKey(text)
		if err != nil {
			return nil, fmt.Errorf("%s answered with a host key that can't be read: %w", u.KnownHostsName(), err)
		}
		if !has(keys, key) {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%s answered with no host key of a type Flux reads", u.KnownHostsName())
	}
	slices.SortFunc(keys, func(a, b Key) int { return strings.Compare(a.text(), b.text()) })
	return keys, nil
}

// Change is what brings a known_hosts list in line with the keys a host has.
type Change struct {
	// Lines is the whole list after the change.
	Lines          []string
	Added, Removed []Key
	// Left are the lines that stay as they are and hold a key for the host that it does not have.
	Left []KnownHost
}

// Changed says whether there is anything to change.
func (c Change) Changed() bool { return len(c.Added)+len(c.Removed) > 0 }

// Update gives the host's lines the keys in place of those they hold. A line for other hosts too loses only this host's
// name; other lines, patterns and lines with a marker such as @cert-authority stay as they are.
func Update(u URL, lines []string, keys []Key) (Change, error) {
	var c Change
	var have []Key
	for i, line := range lines {
		held, err := keysOf(u, line)
		if err != nil {
			return c, fmt.Errorf("known_hosts line %d: %w", i+1, err)
		}
		names, rest := strings.TrimSpace(line), ""
		if end := strings.IndexAny(names, " \t"); end >= 0 {
			names, rest = names[:end], names[end:]
		}
		if len(held) == 0 || strings.HasPrefix(names, "@") {
			c.Lines = append(c.Lines, line)
			continue
		}
		if strings.ContainsAny(names, "*?!") {
			if !has(keys, held[0]) {
				c.Left = append(c.Left, KnownHost{names, held[0]})
			}
			c.Lines = append(c.Lines, line)
			continue
		}
		if has(keys, held[0]) {
			have = append(have, held[0])
			c.Lines = append(c.Lines, line)
			continue
		}
		c.Removed = append(c.Removed, held[0])
		others := slices.DeleteFunc(strings.Split(names, ","), func(n string) bool { return knownhosts.Normalize(n) == u.KnownHostsName() })
		if !strings.HasPrefix(names, "|") && len(others) > 0 {
			c.Lines = append(c.Lines, strings.Join(others, ",")+rest)
		}
	}
	for _, k := range keys {
		if !has(have, k) {
			c.Added = append(c.Added, k)
			c.Lines = append(c.Lines, u.KnownHostsName()+" "+k.text())
		}
	}
	return c, nil
}
