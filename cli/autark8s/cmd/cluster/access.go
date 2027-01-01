// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/tofu"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// clusterName is the command's argument, asked for in a terminal when it is missing.
func clusterName(cmd *cobra.Command, args []string) (name string, err error) {
	if len(args) > 0 {
		name = args[0]
	}
	err = interact.New(cmd).Fill([]interact.Value{interact.Arg("cluster", "the cluster", &name)}, nil)
	return name, err
}

// open returns the environment of the command's project, once it knows the cluster exists.
func open(cmd *cobra.Command, cluster string) (tool.Env, error) {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return tool.Env{}, err
	}
	if _, err := topology.ReadCluster(root, cluster); err != nil {
		return tool.Env{}, err
	}
	return tool.For(root)
}

// reaching are the fields of a topology file that say how to reach the cluster.
var reaching = []string{"id", "api_hostname", "node_pools"}

// take returns the environment of the command's project, and what the named fields of the cluster's topology file state.
func take(cmd *cobra.Command, cluster string, fields ...string) (tool.Env, topology.Cluster, error) {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return tool.Env{}, topology.Cluster{}, err
	}
	p := model.Open(root)
	c, err := p.Cluster(cluster)
	if err != nil {
		return tool.Env{}, topology.Cluster{}, err
	}
	stated, err := c.Read(fields...)
	if err != nil {
		return tool.Env{}, topology.Cluster{}, err
	}
	warn(cmd, p)
	env, err := tool.For(root)
	return env, stated, err
}

// warn says on stderr what is wrong in the files the command read and does not use.
func warn(cmd *cobra.Command, p *model.Project) {
	if warning := p.Elsewhere(); warning != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), warning)
	}
}

// OnFailure is the annotation of the line a command prints on stdout when it fails.
const OnFailure = "on-failure"

func talosconfigCommand() *cobra.Command {
	var hours int
	var role string
	cmd := &cobra.Command{
		Use:   "talosconfig <cluster>",
		Short: "Make a talosconfig and print its path",
		Long: "Signs a short-lived Talos client certificate with the cluster's OS CA, from `talos/<cluster>/secrets.sops.yaml`, " +
			"and writes it as `talosconfig` in the cluster's runtime folder (`autark8s cluster runtime-folder`), which only you can read. Prints its path. " +
			"With other roles than the default, the file is named after them, such as `talosconfig-reader`, and the admin's stays as it is. " +
			"When it fails, it prints `/dev/null` in place of the path, so `talosctl` given it reaches no cluster.\n\n" +
			"It needs your age key. The runtime folder is in memory: `XDG_RUNTIME_DIR` on tmpfs; on macOS, `XDG_RUNTIME_DIR` on a RAM disk, else the RAM disk at `/Volumes/autark8s-runtime`, which it makes when it is missing.",
		Example:           "  talosctl --talosconfig \"$(autark8s cluster talosconfig ci)\" dmesg",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		Annotations:       map[string]string{OnFailure: os.DevNull},
		RunE: func(cmd *cobra.Command, args []string) error {
			if hours < 1 {
				return errors.New("--hours needs a positive number")
			}
			cluster, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			env, stated, err := take(cmd, cluster, reaching...)
			if err != nil {
				return err
			}
			certificate, err := access.Mint(cmd.Context(), env, cluster, role, hours)
			if err != nil {
				return err
			}
			dir, err := runtimedir.Cluster(cmd.Context(), env, cluster)
			if err != nil {
				return err
			}
			path, err := certificate.Talosconfig(stated, dir)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), path)
			return nil
		},
	}
	cmd.Flags().IntVar(&hours, "hours", 12, "how long the certificate is valid, in hours")
	cmd.Flags().StringVar(&role, "role", access.AdminRole, "the certificate's Talos role, or several separated by commas")
	_ = cmd.RegisterFlagCompletionFunc("role", completion.Words(access.TalosRoles...))
	return cmd
}

func runtimeFolderCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "runtime-folder <cluster>",
		Short: "Print the folder in memory that holds a cluster's files",
		Long: "Prints the path of the cluster's runtime folder, where the commands write its decrypted files, and makes the folder, which only you can read, when it is missing. " +
			"It needs no age key.\n\n" +
			"The runtime folder is in memory: `XDG_RUNTIME_DIR` on tmpfs; on macOS, `XDG_RUNTIME_DIR` on a RAM disk, else the RAM disk at `/Volumes/autark8s-runtime`, which it makes when it is missing.",
		Example:           "  folder=\"$(autark8s cluster runtime-folder ci)\" &&\n    ls -l \"$folder\"",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			cluster, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			env, err := open(cmd, cluster)
			if err != nil {
				return err
			}
			dir, err := runtimedir.Cluster(cmd.Context(), env, cluster)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), dir)
			return nil
		},
	}
}

// proxyWait is how long cluster kubeconfig waits for the API.
var proxyWait = access.APIProxy

func kubeconfigCommand() *cobra.Command {
	var oidc bool
	cmd := &cobra.Command{
		Use:   "kubeconfig <cluster>",
		Short: "Make a kubeconfig and print the line to export",
		Long: "Fetches an admin kubeconfig through the hosts' API proxy and writes it as `kubeconfig` in the cluster's runtime folder (`autark8s cluster runtime-folder`), which only you can read. " +
			"Its certificate lasts 12 hours. It needs your age key. While the API doesn't answer, it tries again for up to 5 minutes. " +
			"When it fails, with or without `--oidc`, it prints `export KUBECONFIG=/dev/null`, so the `eval` leaves the shell on no cluster.\n\n" +
			"With `--oidc`, writes a kubeconfig that signs in through the OpenID Connect provider in `talos/oidc.yaml`, with kubelogin, to " +
			"`autark8s/<project-name>/<path-hash>/<cluster>/kubeconfig-oidc` under `${XDG_CONFIG_HOME:-~/.config}`, so each project's folder has its own. It holds no secret and needs no age key.",
		Example:           "  eval \"$(autark8s cluster kubeconfig ci)\"\n  eval \"$(autark8s cluster kubeconfig ci --oidc)\"",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		Annotations:       map[string]string{OnFailure: exportKubeconfig(os.DevNull)},
		RunE: func(cmd *cobra.Command, args []string) error {
			cluster, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			fields := reaching
			if oidc {
				fields = []string{"api_hostname"}
			}
			env, stated, err := take(cmd, cluster, fields...)
			if err != nil {
				return err
			}
			var path string
			if oidc {
				home, err := configHome()
				if err != nil {
					return err
				}
				path, err = access.OIDCKubeconfig(env.Root(), stated, home)
				if err != nil {
					return err
				}
			} else {
				dir, err := runtimedir.Cluster(cmd.Context(), env, cluster)
				if err != nil {
					return err
				}
				path, err = access.Kubeconfig(cmd.Context(), env, stated, dir, proxyWait(cmd.ErrOrStderr()))
				if err != nil {
					return err
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), exportKubeconfig(path))
			return nil
		},
	}
	cmd.Flags().BoolVar(&oidc, "oidc", false, "sign in through the project's OpenID Connect provider instead")
	return cmd
}

// exportKubeconfig is the shell line that points kubectl at the file.
func exportKubeconfig(path string) string { return "export KUBECONFIG=" + shellQuote(path) }

func configHome() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".config"), err
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellQuote writes a word as a POSIX shell reads it back.
func shellQuote(word string) string {
	if plainWord.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func tofuCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "tofu <cluster> -- <tofu args>...",
		Short: "Run OpenTofu in a cluster's root",
		Long: "Runs `autark8s tofu clusters/<cluster>` with the same arguments: `tofu` in `tofu/clusters/<cluster>`, with its state's encryption, the state bucket's credentials " +
			"and a Talos client certificate, valid 2 hours, made for the run. " +
			"For the daily work, `autark8s cluster sync` plans and applies; this is for everything else.\n\n" +
			"It exits with tofu's own code. A path in the arguments is relative to the root's folder.",
		Example:           "  autark8s cluster tofu ci -- plan -detailed-exitcode\n  autark8s cluster tofu ci -- state list",
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			return tofu.Run(cmd, args, func(projectRoot, cluster string) (string, error) {
				_, err := topology.ReadCluster(projectRoot, cluster)
				return "clusters/" + cluster, err
			})
		},
	}
}
