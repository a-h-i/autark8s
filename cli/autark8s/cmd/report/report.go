// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package report prints what a command did to the project, naming each file relative to the project's root.
package report

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Path is path relative to the project's root, with forward slashes; path itself when it is not under root.
func Path(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// Elsewhere prints the warning line about the faults the command does not use, if there is one.
func Elsewhere(w io.Writer, p *model.Project) {
	if warning := p.Elsewhere(); warning != "" {
		fmt.Fprintln(w, warning)
	}
}

// Created prints a "created" line for each path.
func Created(w io.Writer, root string, paths ...string) {
	for _, path := range paths {
		fmt.Fprintf(w, "created %s\n", Path(root, path))
	}
}

// Changed prints a "changed" line for each path.
func Changed(w io.Writer, root string, paths ...string) {
	for _, path := range paths {
		fmt.Fprintf(w, "changed %s\n", Path(root, path))
	}
}

// Saved prints a line for each file that was written or removed.
func Saved(w io.Writer, root string, s model.Saved) {
	Created(w, root, s.Created...)
	Changed(w, root, s.Changed...)
	for _, path := range s.Removed {
		fmt.Fprintf(w, "removed %s\n", Path(root, path))
	}
}

// Plan prints a line for each file the plan wrote or removed.
func Plan(w io.Writer, p entail.Plan) { Changes(w, p.Changes) }

// Save makes the plan's changes, and prints a line for each one it made, also when a later one fails.
func Save(ctx context.Context, w io.Writer, env tool.Env, p entail.Plan) error {
	made, err := p.Save(ctx, env)
	Changes(w, made)
	for _, c := range made {
		if err != nil && c.Action == entail.Replace {
			fmt.Fprintf(w, "the host still has the passphrase that was replaced: take the committed file back with `git restore %s`\n", c.Path)
		}
	}
	return err
}

// Overwrite is Save over files that were edited since the plan read them.
func Overwrite(ctx context.Context, w io.Writer, env tool.Env, p entail.Plan) error {
	made, err := p.Overwrite(ctx, env)
	Changes(w, made)
	return err
}

// Changes prints a line for each change that was made.
func Changes(w io.Writer, changes []entail.Change) {
	done := map[entail.Action]string{entail.Create: "created", entail.Update: "changed", entail.Remove: "removed", entail.Replace: "replaced the passphrase in"}
	for _, c := range changes {
		fmt.Fprintf(w, "%s %s\n", done[c.Action], c.Path)
	}
}

// Secrets prints what bringing the project's secrets in line did, and fails when a file could not be re-encrypted.
func Secrets(w io.Writer, s project.SecretsSync) error {
	if s.Nothing() {
		fmt.Fprintf(w, "%s is current, and every secret is encrypted to the keys it names\n", project.SOPSFile)
		return nil
	}
	if s.ConfigChanged {
		fmt.Fprintf(w, "wrote %s\n", project.SOPSFile)
	}
	for _, path := range s.ReEncrypted {
		fmt.Fprintf(w, "re-encrypted %s\n", path)
	}
	if len(s.Failed) == 0 {
		return nil
	}
	retry := false
	for _, f := range s.Failed {
		retry = retry || f.Retry
		fmt.Fprintf(w, "could not re-encrypt %s: %v\n", f.Path, f.Err)
	}
	if retry {
		fmt.Fprintln(w, "next: run `autark8s secret sync` as an admin who can decrypt them: it re-encrypts what is left")
	}
	return fmt.Errorf("could not re-encrypt %d file(s)", len(s.Failed))
}

// Table prints the rows under the header in aligned columns; a cell that could act on a terminal is quoted, and an empty one is "-".
func Table(w io.Writer, header []string, rows [][]string) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, row := range append([][]string{header}, rows...) {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = "-"
			if cell != "" {
				cells[i] = topology.Printable(cell)
			}
		}
		fmt.Fprintln(t, strings.Join(cells, "\t"))
	}
	_ = t.Flush()
}

// Broken prints why clusters were left out of a list, and then fails, if any were.
func Broken(w io.Writer, broken []error) error {
	if len(broken) == 0 {
		return nil
	}
	fmt.Fprintf(w, "\nBroken clusters:\n%v\n", errors.Join(broken...))
	return errors.New("the list leaves out the broken clusters above")
}
