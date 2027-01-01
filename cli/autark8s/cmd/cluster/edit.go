// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// edit is one command's change of a cluster's own files, saved together with the files that follow from it. A command opens it,
// changes the cluster, plans what follows, shows both, and saves.
type edit struct {
	cmd     *cobra.Command
	session *interact.Session
	root    string
	project *model.Project
	cluster *model.Cluster
	tools   *tool.Env
	// settings is the project file when the command changes it too; save writes it before the cluster's files.
	settings *model.Settings
	// syncFirst says the change needs a cluster sync before the files are pushed.
	syncFirst bool
	// identity is the writer identity this run states, which running the command again does not ask for.
	identity string
}

func openEdit(cmd *cobra.Command, cluster string) (*edit, error) {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return nil, err
	}
	p := model.Open(root)
	c, err := p.WholeCluster(cluster)
	if err != nil {
		return nil, err
	}
	return &edit{cmd: cmd, session: interact.New(cmd), root: root, project: p, cluster: c}, nil
}

// env is the project's environment, read when it is first asked for.
func (e *edit) env() (tool.Env, error) {
	if e.tools == nil {
		env, err := tool.For(e.root)
		if err != nil {
			return tool.Env{}, err
		}
		e.tools = &env
	}
	return *e.tools, nil
}

// plan is the cluster as it is changed, and the files that follow from it. It writes nothing.
func (e *edit) plan() (*model.Resolved, entail.Plan, error) {
	used, err := e.cluster.ResolveToEdit()
	if err != nil {
		return nil, entail.Plan{}, err
	}
	env, err := e.env()
	if err != nil {
		return nil, entail.Plan{}, err
	}
	d, err := dns.For(e.cmd.Context(), env, used)
	if err != nil {
		return nil, entail.Plan{}, err
	}
	files, err := entail.ForSync(e.cmd.Context(), env, used, d.Bridge())
	return used, files, err
}

// show names the files that follow, and what they do in the cluster.
func (e *edit) show(files entail.Plan) {
	for _, c := range files.Changes {
		fmt.Fprintf(e.cmd.OutOrStdout(), "would %s %s\n", c.Action, c.Path)
	}
	nameEffects(e.cmd, e.cluster.Name(), files)
}

// save writes the change and the files that follow once the person agrees, and says whether it did.
func (e *edit) save(files entail.Plan) (bool, error) {
	out := e.cmd.OutOrStdout()
	if e.settings == nil && !e.cluster.Files().Dirty() && len(files.Changes) == 0 {
		fmt.Fprintln(out, "nothing changed")
		return false, nil
	}
	yes, err := e.session.Confirm("make these changes to "+e.cluster.Name()+"?", "nothing changed")
	if err != nil || !yes {
		return false, err
	}
	if err := e.cluster.Check(); err != nil {
		return false, err
	}
	if err := files.Check(); err != nil {
		return false, err
	}
	env, err := e.env()
	if err != nil {
		return false, err
	}
	if e.settings != nil {
		if err := e.settings.Save(); err != nil {
			return false, err
		}
		report.Changed(out, e.root, filepath.Join(e.root, project.File))
	}
	if err := e.write(env, files); err != nil {
		if advice := saveAdvice(e.settings != nil, e.identity); advice != "" {
			err = fmt.Errorf("%w\n%s", err, advice)
		}
		return false, err
	}
	if e.syncFirst {
		fmt.Fprintf(out, "next: `autark8s cluster sync %s`, then commit and push these files\n", e.cluster.Name())
	} else {
		fmt.Fprintln(out, "commit and push these files: Flux applies them")
	}
	return true, nil
}

// saveAdvice is how to finish a change whose save failed; "" when there is nothing to add.
func saveAdvice(projectChanged bool, identity string) string {
	advice := "run this command again to finish"
	if identity != "" {
		advice = "run this command again with --writer " + identity + " to finish"
	} else if !projectChanged {
		return ""
	}
	if projectChanged {
		return project.File + " is changed already: " + advice
	}
	return advice
}

// write makes the secrets the plan needs, and saves the cluster's files.
func (e *edit) write(env tool.Env, files entail.Plan) error {
	out := e.cmd.OutOrStdout()
	made, err := files.WriteSecrets(e.cmd.Context(), env)
	report.Changes(out, made)
	if err != nil {
		return err
	}
	saved, err := e.cluster.Save()
	report.Saved(out, e.root, saved)
	return err
}
