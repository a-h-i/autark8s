// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package gitrepo knows where a project's Git repository is and which SSH host keys its host answers with.
package gitrepo

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh/knownhosts"
)

// URLPattern is what a repository's URL looks like: no password, nothing Flux's substitution or YAML would read.
const URLPattern = `^(ssh://([A-Za-z0-9._-]+@)?|https://)([a-z0-9][a-z0-9.-]*|\[[0-9a-f:]+\])(:[0-9]+)?(/[A-Za-z0-9._~+-]+)+$`

var (
	urlPattern = regexp.MustCompile(URLPattern)
	scpPattern = regexp.MustCompile(`^([A-Za-z0-9._-]+@)?([a-z0-9.-]+):(.+)$`)
)

// GitHubHost is GitHub's SSH host.
const GitHubHost = "github.com"

// URL is a repository's URL, taken apart.
type URL struct {
	// SSH says the repository is read over SSH, not HTTPS.
	SSH bool
	// Host has the brackets of an IPv6 address; Port is empty when the URL has none.
	Host, Port string

	text, path string
}

// ParseURL reads a repository's URL.
func ParseURL(text string) (URL, error) {
	m := urlPattern.FindStringSubmatch(text)
	if m == nil {
		if ssh, ok := sshForm(text); ok {
			return URL{}, fmt.Errorf("repository %q: write it as %s", text, ssh)
		}
		return URL{}, fmt.Errorf("the repository's URL is ssh://<user>@<host>[:<port>]/<path>, or https://<host>[:<port>]/<path> without a user or password")
	}
	return URL{strings.HasPrefix(text, "ssh://"), m[3], strings.TrimPrefix(m[4], ":"), text, strings.TrimPrefix(text, m[1]+m[3]+m[4])}, nil
}

// sshForm is the ssh:// URL of an scp-like address, such as git@host:org/repo; ok is false for any other text.
func sshForm(text string) (url string, ok bool) {
	m := scpPattern.FindStringSubmatch(text)
	if m == nil || strings.Contains(text, "://") {
		return "", false
	}
	return "ssh://" + m[1] + m[2] + "/" + strings.TrimPrefix(m[3], "/"), true
}

func (u URL) String() string { return u.text }

// HTTPS is the repository's HTTPS URL: the same host and path, without an SSH port.
func (u URL) HTTPS() string {
	if !u.SSH {
		return u.text
	}
	return "https://" + u.Host + strings.TrimSuffix(u.path, ".git") + ".git"
}

// IsGitHub says the repository is on GitHub, on SSH's own port.
func (u URL) IsGitHub() bool { return u.Host == GitHubHost && u.port() == "22" }

func (u URL) port() string {
	if u.Port == "" {
		return "22"
	}
	return u.Port
}

// address is the host and port SSH connects to.
func (u URL) address() string { return u.Host + ":" + u.port() }

// KnownHostsName is the host's name in a known_hosts line: with its port, as [host]:port, when that is not 22.
func (u URL) KnownHostsName() string { return knownhosts.Normalize(u.address()) }
