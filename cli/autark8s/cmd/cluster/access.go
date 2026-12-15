// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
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
	return tool.For(root), nil
}

// interruptible makes Ctrl-C, SIGTERM and a closed terminal cancel the command's context, so what it wrote to the runtime folder is removed.
func interruptible(cmd *cobra.Command) (stop func()) {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// nohup starts the command with SIGHUP ignored.
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), signals...)
	cmd.SetContext(ctx)
	return stop
}

func talosconfigCommand() *cobra.Command {
	var hours int
	var role string
	cmd := &cobra.Command{
		Use:   "talosconfig <cluster>",
		Short: "Make a talosconfig and print its path",
		Long: "Signs a short-lived Talos client certificate with the cluster's OS CA, from `talos/<cluster>/secrets.sops.yaml`, " +
			"and writes a talosconfig to `$XDG_RUNTIME_DIR/autark8s/<cluster>/talosconfig`, which only you can read. Prints its path.\n\n" +
			"It needs your age key, and `XDG_RUNTIME_DIR` in memory: tmpfs, or a RAM disk on macOS (`autark8s-ramdisk`).",
		Example: "  talosctl --talosconfig \"$(autark8s cluster talosconfig ci)\" dmesg",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer interruptible(cmd)()
			if hours < 1 {
				return errors.New("--hours needs a positive number")
			}
			cluster, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			env, err := open(cmd, cluster)
			if err != nil {
				return err
			}
			certificate, err := access.Mint(cmd.Context(), env, cluster, role, hours)
			if err != nil {
				return err
			}
			dir, err := access.RuntimeDir(cmd.Context(), env, cluster)
			if err != nil {
				return err
			}
			path, err := certificate.Talosconfig(env.Root(), cluster, dir)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), path)
			return nil
		},
	}
	cmd.Flags().IntVar(&hours, "hours", 12, "how long the certificate is valid, in hours")
	cmd.Flags().StringVar(&role, "role", access.AdminRole, "the certificate's Talos role")
	return cmd
}

// proxyWait is how long cluster kubeconfig waits for the API.
var proxyWait = access.APIProxy

func kubeconfigCommand() *cobra.Command {
	var oidc bool
	cmd := &cobra.Command{
		Use:   "kubeconfig <cluster>",
		Short: "Make a kubeconfig and print the line to export",
		Long: "Fetches an admin kubeconfig through the hosts' API proxy and writes it to `$XDG_RUNTIME_DIR/autark8s/<cluster>/kubeconfig`, which only you can read. " +
			"Its certificate lasts 12 hours. It needs your age key. While the API doesn't answer, it tries again for up to 5 minutes.\n\n" +
			"With `--oidc`, writes a kubeconfig that signs in through the OpenID Connect provider in `talos/oidc.yaml`, with kubelogin, to " +
			"`${XDG_CONFIG_HOME:-~/.config}/autark8s/<cluster>/kubeconfig-oidc`. It holds no secret and needs no age key.",
		Example: "  eval \"$(autark8s cluster kubeconfig ci)\"\n  eval \"$(autark8s cluster kubeconfig ci --oidc)\"",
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
			var path string
			if oidc {
				home, err := configHome()
				if err != nil {
					return err
				}
				path, err = access.OIDCKubeconfig(env.Root(), cluster, home)
				if err != nil {
					return err
				}
			} else {
				dir, err := access.RuntimeDir(cmd.Context(), env, cluster)
				if err != nil {
					return err
				}
				path, err = access.Kubeconfig(cmd.Context(), env, cluster, dir, proxyWait(cmd.ErrOrStderr()))
				if err != nil {
					return err
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "export KUBECONFIG=%s\n", shellQuote(path))
			return nil
		},
	}
	cmd.Flags().BoolVar(&oidc, "oidc", false, "sign in through the project's OpenID Connect provider instead")
	return cmd
}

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
		Long: "Runs `tofu` in `tofu/clusters/<cluster>` with what it needs: its state and plans encrypted with the passphrase in `state.sops.yaml`, " +
			"the state bucket's credentials from `backend.sops.yaml`, and a Talos client certificate, valid 2 hours, made for the run. " +
			"For the daily work, `autark8s cluster sync` plans and applies; this is for everything else.\n\n" +
			"It exits with tofu's own code. A path in the arguments is relative to the root's folder.",
		Example: "  autark8s cluster tofu ci -- plan -detailed-exitcode\n  autark8s cluster tofu ci -- state list",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 1 || len(args) < 2 {
				return errors.New("usage: autark8s cluster tofu <cluster> -- <tofu args>...")
			}
			root, err := openTofu(cmd, args[0], tofu.NeedsCertificate(args[1]))
			if err != nil {
				return err
			}
			return root.Exec(args[1:]...)
		},
	}
}

// openTofu opens the cluster's root, with a Talos certificate when the command needs one.
func openTofu(cmd *cobra.Command, cluster string, certificate bool) (tofu.Root, error) {
	defer interruptible(cmd)()
	env, err := open(cmd, cluster)
	if err != nil {
		return tofu.Root{}, err
	}
	root, err := tofu.Open(cmd.Context(), env, cluster)
	if err != nil || !certificate {
		return root, err
	}
	return root.WithCertificate(cmd.Context())
}
