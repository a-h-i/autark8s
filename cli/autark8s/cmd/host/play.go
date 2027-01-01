// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/ansible"
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// playVerb is a host verb that runs a playbook of the host collection.
type playVerb struct {
	name, playbook, short, long, example string
	// install gives each host a new passphrase before the real run.
	install bool
	// needsPassword makes the hosts' missing password for an ingest of the project's own, and refuses without one for an ingest
	// outside it.
	needsPassword bool
	// writesPeers writes the addresses of each host's API peers to it.
	writesPeers bool
	// neverAsks makes a run without --apply end after the dry run.
	neverAsks bool
	// showsFiles gives the command --verbose, and checksKey gives it --accept-changed-host-key.
	showsFiles, checksKey bool
}

// playOptions are the switches of a host verb.
type playOptions struct {
	verbose, acceptChangedKey bool
	// trace is the file to record the run in; empty records nothing.
	trace string
}

var playVerbs = []playVerb{
	{
		name: "install", playbook: "install", install: true, needsPassword: true, checksKey: true,
		short: "Install hosts from scratch, erasing the drives their files list",
		long: "Installs AlmaLinux on each host from whatever Linux it runs, its installed system or a provider's rescue system, as its host file describes it. **It erases every drive the host file lists.**\n\n" +
			"The dry run prints, per host, the kickstart, the drives it would erase and what they hold, the VMs that run there, and what it found as refusals and information. " +
			"In a terminal it then asks; outside one it installs only with `--apply`. A host that is refused, or fails, leaves the others to finish.\n\n" +
			"Every real install gives each host a new LUKS passphrase before it starts, in `ansible/inventory/host_vars/<host>.sops.yaml`, and the dry run says whose it would replace. " +
			"Commit that file after the install: git's history is the only copy of the passphrase it replaced. `autark8s host passphrase <host>` prints the passphrase.",
		example: "  autark8s host install host-1\n  autark8s host install host-1 host-2 --apply",
	},
	{
		name: "configure", playbook: "host", needsPassword: true, writesPeers: true, showsFiles: true,
		short: "Set up hosts as their files describe them, their drives included",
		long: "Installs each host's packages, makes its drives match its `storage` block, and sets up SSH, libvirt, the bridges and VLANs of its clusters, the firewall, the API proxy and the exporters. " +
			"Alloy sends the host's telemetry to `observability.ingest` of `autark8s.yaml`; in a project that states none, it is installed and off, and one that ran is stopped. " +
			"Where the ingest is a cluster of the project and the hosts have no password for it, the change makes one, before the hosts change. " +
			"The dry run shows the storage plan first, what it would erase, resize and create, then what each role would change.\n\n" +
			"Read the storage plan before applying: making the drives match can erase them. In a terminal it then asks; outside one it changes the hosts only with `--apply`.",
		example: "  autark8s host configure host-1 host-2\n  autark8s host configure host-1 --verbose\n  autark8s host configure host-1 --apply",
	},
	{
		name: "update", playbook: "update", showsFiles: true,
		short:   "Update every package of hosts",
		long:    "Updates every package on each host to the newest its repositories have, and Alloy to the version the release names. An Alloy that runs is restarted when its version changed; one that is off stays off. The dry run lists each package it would install or remove; in a terminal it then asks, outside one it updates only with `--apply`.",
		example: "  autark8s host update host-1\n  autark8s host update host-1 host-2 --apply",
	},
	{
		name: "reboot", playbook: "reboot",
		short: "Reboot hosts one after another, unlocking each",
		long: "Reboots each host, unlocks it with `autark8s host unlock` when its system is encrypted, and waits until it answers, before the next goes down. Every VM on a host stops while it reboots.\n\n" +
			"The dry run lists, per host, the VMs that will stop. In a terminal it then asks; outside one it reboots only with `--apply`.",
		example: "  autark8s host reboot host-1\n  autark8s host reboot host-1 host-2 --apply",
	},
	{
		name: "wipe", playbook: "wipe", neverAsks: true, checksKey: true,
		short: "Erase every drive of hosts and power them off, without asking",
		long: "Erases every drive of each host, from whatever Linux it runs, its installed system or a provider's rescue system, and tells it to power off. Nothing is installed. **Nothing on the drives can be recovered.**\n\n" +
			"**It never asks,** unlike the other host commands. Without `--apply` it changes nothing: it lists, per host, every drive of the server, what it holds and the VMs that run there. With `--apply` it erases them at once, running VMs included.\n\n" +
			"Every drive the server has is overwritten from start to end, those its host file doesn't name too, which takes hours on a large hard disk.\n\n" +
			"It checks the server's SSH key only against the entry in your `~/.ssh/known_hosts` for the host file's address (`<ip>`, or `[<ip>]:<port>` on another port than 22), and refuses a server that answers with another key. " +
			"It does not check against `/etc/ssh/ssh_known_hosts`, the files or host names your `~/.ssh/config` sets, or `@cert-authority` lines. " +
			"**With no such entry, it trusts the first key the server presents, for that run only,** as it does with `--accept-changed-host-key` even when the entry holds another key. " +
			"The key is not saved, so the run with `--apply` trusts whatever answers then: before it, check the fingerprint at the provider and put the server's key in `~/.ssh/known_hosts` under that address.\n\n" +
			"It also refuses when something the jump into the installer needs is missing, such as a kernel that allows `kexec`, the host file's uplink on the server, or an admin's SSH key, and says what. " +
			"A host with a drive that could not be erased, or that the installer doesn't show, stays on, and the command fails and names the drive. " +
			"A drive that only the host file names is a warning.",
		example: "  autark8s host wipe host-1\n  autark8s host wipe host-1 host-2 --apply",
	},
}

func playCommand(v playVerb) *cobra.Command {
	var options playOptions
	cmd := &cobra.Command{
		Use:   v.name + " <host>...",
		Short: v.short,
		Long: v.long + "\n\nEach host is named by its file in `topology/hosts/`.\n\n" +
			"`--trace <file>` records the run in a new file that only you can read: Ansible's own log, with each step and the commands that reached the host. Ansible leaves out what the steps mark as secret.",
		Example:           v.example,
		ValidArgsFunction: completion.Repeated(completion.Host),
		RunE: func(cmd *cobra.Command, hosts []string) error {
			if cmd.ArgsLenAtDash() >= 0 {
				return v.takesNoArguments()
			}
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			session := interact.New(cmd)
			if len(hosts) == 0 && v.neverAsks {
				return errors.New("missing <host>")
			}
			if len(hosts) == 0 {
				var answer string
				if err := session.Fill([]interact.Value{interact.Arg("host", "the hosts, separated by spaces", &answer)}, nil); err != nil {
					return err
				}
				hosts = strings.Fields(answer)
			}
			p := model.Open(root)
			if err := checkHosts(root, hosts); err != nil {
				return err
			}
			env, err := tool.For(root)
			if err != nil {
				return err
			}
			return runPlay(cmd, session, v, env, p, hosts, options)
		},
	}
	interact.AddApply(cmd)
	if v.neverAsks {
		cmd.Flags().Lookup("apply").Usage = "make the change, without asking; without it nothing is changed"
	}
	if v.showsFiles {
		cmd.Flags().BoolVar(&options.verbose, "verbose", false, "also show what changes in each file, line by line")
	}
	cmd.Flags().StringVar(&options.trace, "trace", "", "record the run in this new file: Ansible's own log, with each step and how it reached the host")
	if v.checksKey {
		cmd.Flags().BoolVar(&options.acceptChangedKey, "accept-changed-host-key", false,
			"for this run, trust the SSH key the server answers with, even when known_hosts holds another; a server with no key there is trusted without this")
	}
	return cmd
}

// takesNoArguments refuses arguments after --, and names what there is for what they were needed for.
func (v playVerb) takesNoArguments() error {
	var instead []string
	if v.showsFiles {
		instead = append(instead, "--verbose for --diff")
	}
	instead = append(instead, "--trace <file> for -vvv")
	if v.checksKey {
		instead = append(instead, "--accept-changed-host-key for install_accept_new_host_key")
	}
	return fmt.Errorf("host %s takes no arguments after --: use %s, and ansible/inventory/host_vars/<host>.yaml for other variables", v.name, strings.Join(instead, ", "))
}

// createTrace makes the file a run is recorded in, which only its owner can read, and returns its absolute path.
func createTrace(path string) (string, error) {
	path, err := filepath.Abs(homepath.Expand(path))
	if err != nil {
		return "", fmt.Errorf("--trace: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("--trace: %w", err)
	}
	return path, file.Close()
}

// checkHosts refuses a wrong name and a host without a file; it reads no file.
func checkHosts(root string, hosts []string) error {
	for _, name := range hosts {
		if err := topology.CheckName(topology.HostKind, name); err != nil {
			return err
		}
		if _, err := os.Stat(topology.HostFile(root, name)); err != nil {
			return topology.NoHostFile(name)
		}
	}
	return nil
}

// runPlay shows the dry run and makes the change on the person's yes, or on --apply.
func runPlay(cmd *cobra.Command, session *interact.Session, v playVerb, env tool.Env, p *model.Project, hosts []string, options playOptions) error {
	root := env.Root()
	out := cmd.OutOrStdout()
	held, err := ansible.Hold(env, p, hosts, v.writesPeers)
	if err != nil {
		return err
	}
	// An inventory of the person's own gives the address and the password itself.
	var password entail.Plan
	if v.needsPassword && env.Get("ANSIBLE_INVENTORY") == "" {
		settings, err := p.Settings()
		if err != nil {
			return err
		}
		ingest, address, err := settings.HostIngest()
		if err != nil {
			return err
		}
		var byHand string
		if password, byHand, err = entail.ForHosts(cmd.Context(), env, ingest, address); err != nil {
			return err
		}
		if byHand != "" {
			return fmt.Errorf("%s states an ingest, and the hosts have no password for it: %s", project.File, byHand)
		}
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	for _, line := range effects.Passwords(password.Passwords) {
		fmt.Fprintln(out, line)
	}
	makesPassword := len(password.Changes) > 0
	var passphrases entail.Plan
	if v.install {
		if passphrases, err = entail.ForPassphrases(root, true, hosts...); err != nil {
			return err
		}
	}
	var log string
	if options.trace != "" {
		if log, err = createTrace(options.trace); err != nil {
			return err
		}
	}
	var vars []string
	if options.acceptChangedKey {
		vars = append(vars, `{"install_accept_new_host_key": true}`)
	}
	play := func(check bool, vars []string) error {
		run := ansible.Play{Playbook: v.playbook, Hosts: hosts, Inventory: held.Inventory, Check: check, Diff: options.verbose, Log: log, Vars: vars}
		var written []string
		run.Yes = v.install && !check
		if !check && (v.install || makesPassword) {
			run.BeforeRun = func() error {
				if !v.install {
					return writeSecrets(cmd.Context(), out, env, password)
				}
				written = passphrases.Paths()
				return writeSecrets(cmd.Context(), out, env, password, passphrases)
			}
		}
		env := env
		if v.playbook == "host" {
			// An overwrite is silent for hours. The limit outlasts the network role's rollback.
			env = ansible.KeepAlive(env, 30, 20)
		}
		if err := ansible.Run(cmd.Context(), env, run, out, cmd.ErrOrStderr()); err != nil {
			return err
		}
		for _, path := range written {
			fmt.Fprintf(out, "commit %s: git's history is the only copy of the passphrase it replaced\n", path)
		}
		return nil
	}
	if session.ApplyGiven() {
		return play(false, vars)
	}
	dryVars := vars
	if makesPassword {
		for _, c := range password.Changes {
			fmt.Fprintf(out, "would %s %s\n", c.Action, c.Path)
		}
		// The dry run has no password yet, and the role refuses a host without one.
		standIn, _ := json.Marshal(map[string]string{project.HostsPasswordKey: "made after the dry run"})
		dryVars = append(dryVars, string(standIn))
	}
	if v.install {
		if planned := sayPassphrases(out, hosts, passphrases); len(planned) > 0 {
			counted, _ := json.Marshal(map[string][]string{"install_passphrase_planned": planned})
			dryVars = append(dryVars, string(counted))
		}
	}
	if v.neverAsks {
		return play(true, dryVars)
	}
	unchanged := watch(session, held)
	if err := play(true, dryVars); err != nil {
		return err
	}
	yes, err := session.Confirm(v.name+" "+strings.Join(hosts, ", ")+"?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := unchanged(); err != nil {
		return err
	}
	return play(false, vars)
}

// watch is the comparison to make after the person's yes, or nil where there can be none.
func watch(session *interact.Session, held ansible.Held) (unchanged func() error) {
	if !session.CanConfirm() {
		return nil
	}
	return held.Watch()
}

// writeSecrets makes the hosts' password, with its line in the ingest's list, and the secrets of the others, once all are encrypted.
func writeSecrets(ctx context.Context, w io.Writer, env tool.Env, password entail.Plan, others ...entail.Plan) error {
	all, err := entail.Join(password, others...)
	if err != nil {
		return err
	}
	if err := report.Save(ctx, w, env, all); err != nil {
		return err
	}
	switch len(password.Changes) {
	case 0:
	case 1:
		fmt.Fprintf(w, "commit and push %s\n", password.Changes[0].Path)
	default:
		fmt.Fprintf(w, "commit and push %s: Flux gives the ingest its list of users\n", strings.Join(password.Paths(), " and "))
	}
	return nil
}

// sayPassphrases says which passphrases the plan, which has one for each host, makes or replaces, and returns the hosts that have none yet.
func sayPassphrases(w io.Writer, hosts []string, plan entail.Plan) []string {
	var made []string
	for i, c := range plan.Changes {
		if c.Action == entail.Replace {
			fmt.Fprintf(w, "would replace the passphrase of %s in %s\n", hosts[i], c.Path)
			continue
		}
		fmt.Fprintf(w, "would %s %s: %s's LUKS passphrase\n", c.Action, c.Path, hosts[i])
		made = append(made, hosts[i])
	}
	return made
}
