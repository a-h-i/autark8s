// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tofu"
)

// takeover takes a cluster off the dns.tf its root keeps beside the DNS its project states: what dns.tf made leaves
// the OpenTofu state and stays at its provider, and dns.tf is deleted. Nothing dns.tf made changes at its provider.
type takeover struct {
	file tofu.DNSFile
	// held are dns.tf's resources the state still holds.
	held []tofu.Held
}

// readTakeover reads the cluster's dns.tf when its project states DNS, or returns nil.
func (s sync) readTakeover() (*takeover, error) {
	if !s.dns.Stated() {
		return nil, nil
	}
	f, ok, err := tofu.ReadDNSFile(s.env.Root(), s.cluster)
	if err != nil || !ok {
		return nil, err
	}
	return &takeover{file: f}, nil
}

// readHeld reads which of dns.tf's resources the state holds, with their IDs. It stops on a moved block whose from the
// state still holds: OpenTofu plans nothing that leaves out half of a move, and the move is the root's to apply.
func (t *takeover) readHeld(ctx context.Context, root tofu.Root, cluster string) error {
	addresses := slices.Clone(t.file.Resources)
	for _, m := range t.file.Moved {
		addresses = append(addresses, m.From)
	}
	held, err := root.Held(ctx, addresses)
	if err != nil {
		return err
	}
	var unmoved []string
	for _, h := range held {
		if slices.Contains(t.file.Resources, h.Address) {
			t.held = append(t.held, h)
			continue
		}
		for _, m := range t.file.Moved {
			if m.From == h.Address {
				unmoved = append(unmoved, fmt.Sprintf("%s: the state holds %s, which it moves to %s", m.At, m.From, m.To))
			}
		}
	}
	if len(unmoved) > 0 {
		return fmt.Errorf("sync takes %s off %s, but a move it declares is not applied yet:\n  %s\n"+
			"apply it first, with %s as it is: `autark8s cluster tofu %s -- apply`; then run sync again",
			cluster, t.file.Rel, strings.Join(unmoved, "\n  "), t.file.Rel, cluster)
	}
	return nil
}

// show prints what the takeover would do: each address it removes from the state with its ID, and dns.tf's deletion.
func (t *takeover) show(out io.Writer, cluster string) {
	fmt.Fprintf(out, "would take %s off %s: what it made leaves the OpenTofu state and stays at its provider; `tofu import <address> <id>` brings one back\n", cluster, t.file.Rel)
	for _, h := range t.held {
		for _, i := range h.Instances {
			fmt.Fprintf(out, "  would remove %s from the state: id %s\n", i.Address, i.ID)
		}
	}
	fmt.Fprintf(out, "  would delete %s\n", t.file.Rel)
}

// do removes dns.tf's resources from the state, then deletes dns.tf: a run cut between the two leaves nothing in the
// state that a plan would destroy.
func (t *takeover) do(ctx context.Context, root tofu.Root, projectRoot string, out io.Writer) error {
	var addresses []string
	for _, h := range t.held {
		addresses = append(addresses, h.Address)
	}
	if err := root.StateRemove(ctx, addresses); err != nil {
		return err
	}
	for _, h := range t.held {
		for _, i := range h.Instances {
			fmt.Fprintf(out, "removed %s from the state: id %s\n", i.Address, i.ID)
		}
	}
	if err := t.file.Remove(projectRoot); err != nil {
		return err
	}
	fmt.Fprintf(out, "deleted %s: commit its removal\n", t.file.Rel)
	return nil
}
