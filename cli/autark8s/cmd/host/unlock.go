// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/unlock"
)

// unlockWaits are the waits of host unlock.
var unlockWaits = unlock.Defaults

func unlockCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "unlock <host>... [-- <ssh options>]",
		Short: "Unlock the encrypted root of rebooted hosts",
		Long: "Answers the passphrase prompt of each host's initramfs over SSH with `luks_passphrase` from `ansible/inventory/host_vars/<host>.sops.yaml`, one host after another. " +
			"The passphrase is held in memory only, and is typed after the prompt appears: an initramfs that answers before it asks is waited for, up to four minutes, as one with a drive of its mirror gone asks only after about two. " +
			"It fails when the initramfs still asks for a passphrase afterwards.\n\n" +
			"Once every host has its passphrase, it waits until each installed system answers over SSH, so that the next command can reach it. " +
			"It fails for a host whose system does not answer within ten minutes.\n\n" +
			"The host must answer with a key in `known_hosts`: a host with an unknown key gets no passphrase. Options after `--` go to `ssh` as they are.",
		Example:           "  autark8s host unlock host-1\n  autark8s host unlock host-1 host-2",
		ValidArgsFunction: completion.Repeated(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			hosts, options := args, []string(nil)
			if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				hosts, options = args[:dash], args[dash:]
			}
			if len(hosts) == 0 {
				var answer string
				if err := interact.New(cmd).Fill([]interact.Value{interact.Arg("host", "the hosts, separated by spaces", &answer)}, nil); err != nil {
					return err
				}
				hosts = strings.Fields(answer)
			}
			p := model.Open(root)
			opened := make([]*model.Host, len(hosts))
			for i, h := range hosts {
				if opened[i], err = p.Host(h); err != nil {
					return err
				}
			}
			addresses := map[string]string{}
			for i, h := range hosts {
				stated, err := opened[i].ReadToReach("address")
				if err != nil {
					return err
				}
				addresses[h] = stated.Address
				if err := project.CheckPassphraseFile(root, h); err != nil {
					return err
				}
			}
			report.Elsewhere(cmd.ErrOrStderr(), p)
			u := unlockWaits
			env, err := tool.For(root)
			if err != nil {
				return err
			}
			u.Env, u.SSHOptions, u.Err = env.Vars(), options, cmd.ErrOrStderr()
			var accepted []string
			unlockOne := func(h string) error {
				passphrase, err := project.ReadPassphrase(cmd.Context(), env, h)
				if err != nil {
					return err
				}
				if err := u.Host(cmd.Context(), addresses[h], passphrase); err != nil {
					if errors.Is(err, unlock.ErrRefused) {
						return refused(err, h)
					}
					return err
				}
				accepted = append(accepted, addresses[h])
				fmt.Fprintf(cmd.OutOrStdout(), "%s: passphrase accepted\n", addresses[h])
				return nil
			}
			for _, h := range hosts {
				if err := unlockOne(h); err != nil {
					if len(accepted) > 0 {
						fmt.Fprintf(cmd.ErrOrStderr(), "not waited for, and still starting: %s\n", strings.Join(accepted, ", "))
					}
					return err
				}
			}
			return waitForSystems(cmd, u, hosts, addresses)
		},
	}
}

// waitForSystems waits for all the unlocked hosts at once, and says of each whether it came back.
func waitForSystems(cmd *cobra.Command, u unlock.Unlocker, hosts []string, addresses map[string]string) error {
	all := make([]string, len(hosts))
	for i, h := range hosts {
		all[i] = addresses[h]
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "waiting up to %.0f minutes for the system of %s to answer over SSH\n", u.BackWait.Minutes(), strings.Join(all, ", "))
	type answer struct {
		host int
		err  error
	}
	answers := make(chan answer)
	for i, address := range all {
		go func() { answers <- answer{i, u.Back(cmd.Context(), address)} }()
	}
	failed := make([]error, len(hosts))
	for range hosts {
		a := <-answers
		if a.err != nil {
			failed[a.host] = fmt.Errorf("%s: %w", hosts[a.host], a.err)
			continue
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s: the system answers over SSH\n", all[a.host])
	}
	if cut := cmd.Context().Err(); cut != nil {
		var starting []string
		for i, err := range failed {
			if err != nil {
				starting = append(starting, all[i])
			}
		}
		if len(starting) > 0 {
			return fmt.Errorf("%w while waiting for %s: the passphrase was accepted, and the system is still starting", cut, strings.Join(starting, ", "))
		}
	}
	return errors.Join(failed...)
}

// refused points at git for the passphrase an install may have replaced.
func refused(err error, host string) error {
	rel := filepath.ToSlash(project.HostVarsSecrets(host))
	return fmt.Errorf("%w\nan install may have replaced the passphrase: the one before it is in an earlier commit of %s. To read it, from the project's root:\n"+
		"  git log --oneline -- %s\n"+
		"  git show <commit>:./%s | sops decrypt --input-type yaml --output-type yaml --extract '[\"luks_passphrase\"]' /dev/stdin", err, rel, rel, rel)
}
