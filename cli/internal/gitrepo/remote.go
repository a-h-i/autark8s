// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// NamedRemote is a git remote of the project's checkout.
type NamedRemote struct {
	Name string
	URL  URL
}

// Remote is the checkout's remote that Flux can read over SSH: origin, or the one the branch follows when there is no origin.
// An scp-like address, such as git@host:org/repo, becomes its ssh:// URL. No error holds the address, which may hold a password.
func Remote(ctx context.Context, env tool.Env) (NamedRemote, error) {
	name := "origin"
	address, err := git(ctx, env, "remote", "get-url", name)
	if err != nil {
		upstream, err := git(ctx, env, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
		remote, _, ok := strings.Cut(upstream, "/")
		if err != nil || !ok {
			return NamedRemote{}, errors.New("this checkout has no git remote to take the URL from")
		}
		name = remote
		if address, err = git(ctx, env, "remote", "get-url", name); err != nil {
			return NamedRemote{}, errors.New("this checkout has no git remote to take the URL from")
		}
	}
	if strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://") {
		return NamedRemote{}, fmt.Errorf("the git remote %s is over HTTPS, and Flux reads the repository with an SSH deploy key: give its ssh:// URL", name)
	}
	if m := scpPattern.FindStringSubmatch(address); m != nil && !strings.Contains(address, "://") {
		address = "ssh://" + m[1] + m[2] + "/" + strings.TrimPrefix(m[3], "/")
	}
	u, err := ParseURL(address)
	if err != nil {
		return NamedRemote{}, fmt.Errorf("the git remote %s is not an SSH address Flux can use: give the repository's ssh:// URL", name)
	}
	return NamedRemote{name, u}, nil
}

func git(ctx context.Context, env tool.Env, args ...string) (string, error) {
	out, err := env.Output(ctx, nil, "git", args...)
	return strings.TrimSpace(string(out)), err
}
