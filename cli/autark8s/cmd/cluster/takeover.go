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

// takeover takes a cluster off the dns.tf its root keeps once the project states dns.infra.provider. What dns.tf made stays
// at its provider, unchanged. The zero takeover takes nothing.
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

// preview reads what the state holds of dns.tf's and prints what the takeover would do: each address it removes from the
// state with its ID, the providers it takes out, and dns.tf's deletion. It stops on a move dns.tf declares that the state has not
// taken, which is the root's to apply, and on a resource that would lose its provider.
func (t takeover) preview(ctx context.Context, root tofu.Root, out io.Writer) (previewed, error) {
	if !t.found {
		return previewed{}, nil
	}
	state, err := t.file.InState(ctx, root)
	if err != nil {
		return previewed{}, err
	}
	if len(state.Unmoved) > 0 {
		var lines []string
		for _, m := range state.Unmoved {
			lines = append(lines, fmt.Sprintf("%s: the state holds %s, which it moves to %s", m.At, m.From, m.To))
		}
		return previewed{}, fmt.Errorf("sync takes %s off %s, but a move it declares is not applied yet:\n  %s\n"+
			"apply it first, with %s as it is: `autark8s cluster tofu %s -- apply`; then run sync again",
			t.cluster, t.file.Rel, strings.Join(lines, "\n  "), t.file.Rel, t.cluster)
	}
	unused, err := t.file.UnusedProviders()
	if err != nil {
		return previewed{}, err
	}
	if err := t.refuseStranded(t.file.Stranded(state, unused)); err != nil {
		return previewed{}, err
	}
	fmt.Fprintf(out, "would take %s off %s: what it made leaves the OpenTofu state and stays at its provider; `tofu import <address> <id>` brings one back\n", t.cluster, t.file.Rel)
	for _, h := range state.Held {
		for _, i := range h.Instances {
			fmt.Fprintf(out, "  would remove %s\n", fromState(i))
		}
	}
	for _, f := range unused.Files {
		pronoun := "it"
		if len(f.Names) > 1 {
			pronoun = "them"
		}
		fmt.Fprintf(out, "  would take %s out of %s: nothing else uses %s\n", strings.Join(f.Names, " and "), f.Rel, pronoun)
	}
	fmt.Fprintf(out, "  would delete %s\n", t.file.Rel)
	return previewed{t, state}, nil
}

// refuseStranded refuses a takeover that takes the provider of other resources away, naming each and the ways out.
func (t takeover) refuseStranded(stranded []tofu.Stranded) error {
	if len(stranded) == 0 {
		return nil
	}
	var lines []string
	for _, s := range stranded {
		why := "no file names once " + t.file.Rel + " is gone"
		if s.Configured {
			why = "only " + t.file.Rel + " configures"
		}
		lines = append(lines, fmt.Sprintf("%s needs the provider %s, which %s", s.Address, s.Provider, why))
	}
	return fmt.Errorf("sync takes %s off %s, but the state holds resources that would lose their provider, and OpenTofu's plan would fail or lack the provider's settings:\n  %s\n"+
		"to keep managing one, have its block and its provider's configuration in another file of the root; "+
		"to stop managing one, which leaves it at its provider, run `autark8s cluster tofu %s -- state rm <address>`; then run sync again",
		t.cluster, t.file.Rel, strings.Join(lines, "\n  "), t.cluster)
}

// fromState names an instance that leaves the state, with its ID when it has one.
func fromState(i tofu.Instance) string {
	if i.ID == "" {
		return i.Address + " from the state"
	}
	return i.Address + " from the state: id " + i.ID
}

// previewed is a takeover whose state was read and shown. The zero previewed does nothing.
type previewed struct {
	takeover
	state tofu.InState
}

// do removes what dns.tf declares from the state, takes out the providers only it used, then deletes dns.tf: a run cut
// before the end leaves dns.tf, which makes the next run finish, and nothing in the state that a plan would destroy.
func (p previewed) do(ctx context.Context, root tofu.Root, out io.Writer) error {
	if !p.found {
		return nil
	}
	var addresses []string
	for _, h := range p.state.Held {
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
	for _, h := range p.state.Held {
		for _, i := range h.Instances {
			fmt.Fprintf(out, "removed %s\n", fromState(i))
		}
	}
	if err := p.removeProviders(out); err != nil {
		return fmt.Errorf("%w\nthe state no longer holds %s's resources: run sync again once this is fixed", err, p.file.Rel)
	}
	if err := p.file.Remove(); err != nil {
		return fmt.Errorf("%w\nthe state no longer holds %s's resources: delete it, then run sync again", err, p.file.Rel)
	}
	fmt.Fprintf(out, "deleted %s: commit its removal\n", p.file.Rel)
	return nil
}

// removeProviders takes the providers only dns.tf used out of the root, read anew so that an edit made since the preview stays.
func (p previewed) removeProviders(out io.Writer) error {
	unused, err := p.file.UnusedProviders()
	if err != nil {
		return err
	}
	wrote, err := unused.Remove()
	for _, f := range wrote {
		fmt.Fprintf(out, "took %s out of %s: commit it\n", strings.Join(f.Names, " and "), f.Rel)
	}
	return err
}
