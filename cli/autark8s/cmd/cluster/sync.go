// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func syncCommand() *cobra.Command {
	var check, filesOnly bool
	cmd := &cobra.Command{
		Use:   "sync <cluster>",
		Short: "Bring a cluster in line with its topology",
		Long: "Renders the files that follow from the topology: the cluster's `cluster-vars.yaml` and `lb-pools.yaml`, `kubernetes/settings/observability-vars.yaml`, " +
			"and `kubernetes/<cluster>/controllers/generated/`, which lists TopoLVM with its storage classes while a node has a data disk. " +
			"Then shows what would change in them, and OpenTofu's plan for the cluster's VMs.\n\n" +
			"In a terminal it asks before it changes anything; elsewhere it changes nothing without `--apply`. " +
			"It applies the plan it showed, then writes the files: commit and push them, and Flux applies them.\n\n" +
			"When the last data disk goes, TopoLVM goes with it. The command refuses that while the cluster holds TopoLVM volumes, or when the cluster doesn't answer.\n\n" +
			"`--check` and `--files-only` run no OpenTofu and need no age key and no cluster.",
		Example: "  autark8s cluster sync ci\n  autark8s cluster sync ci --apply\n  autark8s cluster sync ci --check",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer interruptible(cmd)()
			cluster, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			env, err := open(cmd, cluster)
			if err != nil {
				return err
			}
			files, err := entail.For(env.Root(), cluster)
			if err != nil {
				return err
			}
			switch {
			case check:
				return checkFiles(cluster, files)
			case filesOnly:
				return writeFiles(cmd, cluster, files)
			}
			s := sync{cmd: cmd, env: env, cluster: cluster, files: files}
			return s.run()
		},
	}
	interact.AddApply(cmd)
	cmd.Flags().BoolVar(&check, "check", false, "only check the rendered files: name each that doesn't match the topology, and exit 1 when one doesn't")
	cmd.Flags().BoolVar(&filesOnly, "files-only", false, "only write the rendered files, without asking; refuses when TopoLVM would go")
	cmd.MarkFlagsMutuallyExclusive("check", "files-only", "apply")
	return cmd
}

func checkFiles(cluster string, files entail.Plan) error {
	if len(files.Changes) == 0 {
		return nil
	}
	var stale strings.Builder
	for _, c := range files.Changes {
		fmt.Fprintf(&stale, "\n  would %s %s", c.Action, c.Path)
	}
	return fmt.Errorf("%s's files don't match its topology: run `autark8s cluster sync %s`%s", cluster, cluster, stale.String())
}

func writeFiles(cmd *cobra.Command, cluster string, files entail.Plan) error {
	if files.RemovesTopoLVM {
		return fmt.Errorf("%s has no data disk any more, so TopoLVM would go: run `autark8s cluster sync %s`, which first asks the cluster for its volumes", cluster, cluster)
	}
	if len(files.Changes) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "%s's files match its topology\n", cluster)
		return nil
	}
	return write(cmd, files)
}

// write makes the changes to the files and names each.
func write(cmd *cobra.Command, files entail.Plan) error {
	if err := files.Write(); err != nil {
		return err
	}
	done := map[entail.Action]string{entail.Create: "created", entail.Update: "changed", entail.Remove: "removed"}
	for _, c := range files.Changes {
		fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", done[c.Action], c.Path)
	}
	return nil
}

// sync is one run of cluster sync.
type sync struct {
	cmd     *cobra.Command
	env     tool.Env
	cluster string
	files   entail.Plan
}

func (s sync) run() error {
	ctx, out, errOut := s.cmd.Context(), s.cmd.OutOrStdout(), s.cmd.ErrOrStderr()
	for _, c := range s.files.Changes {
		fmt.Fprintf(out, "would %s %s\n", c.Action, c.Path)
	}
	if s.files.RemovesTopoLVM {
		fmt.Fprintf(out, "would remove TopoLVM from %s: its storage classes and its node pods\n", s.cluster)
		fmt.Fprintln(out, "  remove your own patches of its storage classes too, such as the one that makes a class the default")
	}

	root, err := tofu.Open(ctx, s.env, s.cluster)
	if err != nil {
		return err
	}
	lockChanged, err := root.Init(ctx)
	if err != nil {
		return err
	}
	nothing := "nothing changed"
	if lockChanged {
		fmt.Fprintf(out, "changed %s: commit it\n", root.LockFile())
		nothing = "nothing else changed"
	}
	private, remove, err := access.Private(ctx, s.env, s.cluster)
	if err != nil {
		return err
	}
	defer remove()
	if s.files.RemovesTopoLVM {
		if err := s.refuseVolumes(ctx, private); err != nil {
			return err
		}
	}

	if root, err = root.WithCertificate(ctx); err != nil {
		return err
	}
	planFile := filepath.Join(private, "plan")
	vmChanges, err := root.Plan(ctx, planFile, out, errOut)
	if err != nil {
		if s.files.RemovesTopoLVM && ctx.Err() == nil {
			fmt.Fprintf(errOut, "if tofu names a data disk: `autark8s cluster tofu %s -- state rm '<address>'` takes it out of the state and leaves the volume on the host\n", s.cluster)
		}
		return err
	}
	if !vmChanges && len(s.files.Changes) == 0 {
		fmt.Fprintf(out, "%s matches its topology: %s\n", s.cluster, nothing)
		return nil
	}

	session := interact.New(s.cmd)
	if apply, _ := s.cmd.Flags().GetBool("apply"); !apply && !session.Terminal() {
		fmt.Fprintf(errOut, "dry run: %s; pass --apply to make the change\n", nothing)
		return nil
	}
	err = session.Apply("make these changes to " + s.cluster + "?")
	if errors.Is(err, interact.ErrNotApplied) {
		fmt.Fprintln(errOut, nothing)
		return nil
	}
	if err != nil {
		return err
	}

	// The files come last: they stay stale after a failed apply, so the next run asks for the volumes again.
	if vmChanges {
		if root, err = root.WithCertificate(ctx); err != nil {
			return err
		}
		if err := root.Apply(ctx, planFile, out, errOut); err != nil {
			return err
		}
	}
	if len(s.files.Changes) == 0 {
		return nil
	}
	if err := write(s.cmd, s.files); err != nil {
		return err
	}
	fmt.Fprintln(out, "commit and push these files: Flux applies them")
	return nil
}

// answerLimit is how long the cluster has for each answer about its volumes.
var answerLimit = 20 * time.Second

// refuseVolumes fails when the cluster holds TopoLVM volumes, and when it can't be asked.
func (s sync) refuseVolumes(ctx context.Context, private string) error {
	volumes, err := s.volumes(ctx, private)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		generated := path.Join("kubernetes", s.cluster, "controllers", entail.Folder, "kustomization.yaml")
		return fmt.Errorf("can't tell whether %s holds TopoLVM volumes, so TopoLVM stays: %w\nif the cluster was never made, write `resources: []` in %s and run this again", s.cluster, err, generated)
	}
	if len(volumes) > 0 {
		return fmt.Errorf("%s holds TopoLVM volumes, so TopoLVM stays; delete their claims first:\n  %s", s.cluster, strings.Join(volumes, "\n  "))
	}
	return nil
}

// volumes are the cluster's TopoLVM volumes, each with its node.
func (s sync) volumes(ctx context.Context, private string) ([]string, error) {
	kubeconfig, err := access.Kubeconfig(ctx, s.env, s.cluster, private, access.Once(answerLimit))
	if err != nil {
		return nil, err
	}
	get := func(args ...string) ([]byte, error) {
		limited, cancel := context.WithTimeout(ctx, answerLimit)
		defer cancel()
		return s.env.Output(limited, nil, "kubectl", append([]string{"--kubeconfig", kubeconfig, "get"}, args...)...)
	}
	const kind = "logicalvolumes.topolvm.io"
	crd, err := get("crd", kind, "--ignore-not-found", "-o", "name")
	if err != nil || strings.TrimSpace(string(crd)) == "" {
		return nil, err
	}
	raw, err := get(kind, "-o", "json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Items *[]struct {
			Metadata struct{ Name string }
			Spec     struct{ NodeName string }
		}
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("kubectl get %s: %w", kind, err)
	}
	if list.Items == nil {
		return nil, fmt.Errorf("kubectl get %s: no list in its answer", kind)
	}
	var volumes []string
	for _, v := range *list.Items {
		volumes = append(volumes, v.Metadata.Name+" on "+v.Spec.NodeName)
	}
	return volumes, nil
}
