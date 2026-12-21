// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tofu"
)

// takeover takes a cluster off the dns.tf its root keeps once the project states dns.infra.provider: what dns.tf made
// leaves the OpenTofu state and stays at its provider, and dns.tf is deleted. Nothing dns.tf made changes at its
// provider. The zero takeover takes nothing.
type takeover struct {
	cluster string
	file    tofu.DNSFile
	found   bool
	// left is the dns.tf a project without dns.infra.provider keeps, which makes the cluster's infra records.
	left string
}

// readTakeover reads the cluster's dns.tf when the project states dns.infra.provider, and otherwise names the dns.tf it leaves.
func (s sync) readTakeover() (takeover, error) {
	if !s.dns.Stated() {
		return takeover{}, nil
	}
	if !s.dns.MakesInfra() {
		if rel, ok := tofu.DNSFileRel(s.env.Root(), s.cluster); ok {
			return takeover{left: rel}, nil
		}
		return takeover{}, nil
	}
	f, ok, err := tofu.ReadDNSFile(s.env.Root(), s.cluster)
	return takeover{cluster: s.cluster, file: f, found: ok}, err
}

// preview reads which of dns.tf's resources the state holds and prints what the takeover would do: each address it
// removes from the state with its ID, and dns.tf's deletion. It stops on a move dns.tf declares that the state has not
// taken, which is the root's to apply.
func (t takeover) preview(ctx context.Context, root tofu.Root, out io.Writer) (previewed, error) {
	if !t.found {
		return previewed{}, nil
	}
	held, unmoved, err := t.file.Held(ctx, root)
	if err != nil {
		return previewed{}, err
	}
	if len(unmoved) > 0 {
		var lines []string
		for _, m := range unmoved {
			lines = append(lines, fmt.Sprintf("%s: the state holds %s, which it moves to %s", m.At, m.From, m.To))
		}
		return previewed{}, fmt.Errorf("sync takes %s off %s, but a move it declares is not applied yet:\n  %s\n"+
			"apply it first, with %s as it is: `autark8s cluster tofu %s -- apply`; then run sync again",
			t.cluster, t.file.Rel, strings.Join(lines, "\n  "), t.file.Rel, t.cluster)
	}
	fmt.Fprintf(out, "would take %s off %s: what it made leaves the OpenTofu state and stays at its provider; `tofu import <address> <id>` brings one back\n", t.cluster, t.file.Rel)
	for _, h := range held {
		for _, i := range h.Instances {
			fmt.Fprintf(out, "  would remove %s from the state: id %s\n", i.Address, i.ID)
		}
	}
	fmt.Fprintf(out, "  would delete %s\n", t.file.Rel)
	return previewed{t, held}, nil
}

// previewed is a takeover whose state was read and shown. The zero previewed does nothing.
type previewed struct {
	takeover
	// held are dns.tf's resources the state holds.
	held []tofu.Held
}

// do removes dns.tf's resources from the state, then deletes dns.tf: a run cut between the two leaves nothing in the
// state that a plan would destroy.
func (p previewed) do(ctx context.Context, root tofu.Root, out io.Writer) error {
	if !p.found {
		return nil
	}
	var addresses []string
	for _, h := range p.held {
		addresses = append(addresses, h.Address)
	}
	if err := root.StateRemove(ctx, addresses); err != nil {
		switch {
		case ctx.Err() != nil:
			return fmt.Errorf("%w during tofu state rm: the state may or may not have changed; run sync again", err)
		case errors.Is(err, tofu.ErrLocked):
			return fmt.Errorf("%w\nthe DNS is adopted and the state is unchanged: run sync again once the lock is released", err)
		}
		return err
	}
	for _, h := range p.held {
		for _, i := range h.Instances {
			fmt.Fprintf(out, "removed %s from the state: id %s\n", i.Address, i.ID)
		}
	}
	if err := p.file.Remove(); err != nil {
		return fmt.Errorf("%w\nthe state no longer holds %s's resources: delete it, then run sync again", err, p.file.Rel)
	}
	fmt.Fprintf(out, "deleted %s: commit its removal\n", p.file.Rel)
	return nil
}
