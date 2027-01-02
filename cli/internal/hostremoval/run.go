// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Files are the host's own files, relative to the project's root, in the order they are deleted: the host is the
// project's until the last one is gone.
func (p Plan) Files() []string {
	file := topology.HostFile("", p.Host)
	if !p.secrets {
		return []string{file}
	}
	return []string{project.HostVarsSecrets(p.Host), file}
}

// Run makes the plan in the project at root and prints each step once it is done. A cluster's state goes before its file,
// so that no file is without the host while its state still holds it.
func (p Plan) Run(ctx context.Context, root string, out io.Writer) error {
	if err := p.check(root); err != nil {
		return err
	}
	for _, step := range p.steps(root) {
		err := ctx.Err()
		said := ""
		if err == nil {
			said, err = step(ctx)
		}
		if err != nil {
			return fmt.Errorf("%w\n%s is not removed yet: run the same command again, and it finishes", err, p.Host)
		}
		if said != "" {
			fmt.Fprintln(out, said)
		}
	}
	return nil
}

// check refuses, before the first step, a file that changed since it was read, and a secrets file made since.
func (p Plan) check(root string) error {
	for _, c := range p.Clusters {
		if !c.EditsFile {
			continue
		}
		if err := c.held.Check(); err != nil {
			return err
		}
	}
	if !p.secrets && hasSecrets(root, p.Host) {
		return fmt.Errorf("%s was not there before: run the command again; nothing was changed", project.HostVarsSecrets(p.Host))
	}
	return p.host.Check()
}

// steps do one change each, and say what it was.
func (p Plan) steps(root string) []func(context.Context) (string, error) {
	var steps []func(context.Context) (string, error)
	for _, c := range p.Clusters {
		if c.Forgotten > 0 {
			steps = append(steps, func(ctx context.Context) (string, error) {
				return fmt.Sprintf("removed %s from %s's OpenTofu state: %d objects", p.Host, c.Cluster, c.Forgotten), c.root.ForgetHost(ctx, p.Host)
			})
		}
		if c.EditsFile {
			steps = append(steps, func(context.Context) (string, error) {
				_, err := c.held.Save()
				return "changed " + topology.ClusterFile("", c.Cluster), err
			})
		}
	}
	if p.secrets {
		steps = append(steps, func(context.Context) (string, error) {
			secrets := project.HostVarsSecrets(p.Host)
			return deleted(secrets, os.Remove(filepath.Join(root, secrets)))
		})
	}
	return append(steps, func(context.Context) (string, error) {
		return deleted(topology.HostFile("", p.Host), p.host.Delete())
	})
}

// deleted says that the file is gone, or nothing when it was gone already.
func deleted(rel string, err error) (string, error) {
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return "deleted " + rel, err
}
