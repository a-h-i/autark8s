// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/ansible"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/prove"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// unreachable is what ansible-playbook exits with when the host does not answer.
const unreachable = 4

const replaceDriveByHand = "https://autark8s.org/docs/latest/procedures/replace-a-mirrored-drive-by-hand/"

func replaceDriveCommand() *cobra.Command {
	var old, fresh string
	cmd := &cobra.Command{
		Use:   "replace-drive <host>",
		Short: "Replace a failed drive of a mirrored system",
		Long: "For a host whose `storage.system.on` names an array of two drives. With no flag it only looks: it prints the drives and arrays, and the next command.\n\n" +
			"`--old <drive id>` takes that drive out of every array, so that it can be swapped. The drive may already be gone from the server. " +
			"First it shows which drive goes, which one stays and what would be done; in a terminal it then asks, outside one it changes the host only with `--apply`. " +
			"It refuses unless the other drive has a whole copy of every array and can start the host. " +
			"At the end it prints the serial of the drive to have swapped, and of the one that must stay.\n\n" +
			"`--new <drive id>` fills the drive that was put in: it erases it, whatever is on it, and copies everything from the drive that stayed. " +
			"First it shows both drives and what would be erased, and asks in the same way. It refuses a drive that the server uses. " +
			"It then waits for the copies and prints how far they are. Ctrl-C is safe: the copy goes on without it.\n\n" +
			"The command never picks a drive. Given again after an interruption, it goes on where it was, and erases nothing that was copied.",
		Example:           "  autark8s host replace-drive host-1\n  autark8s host replace-drive host-1 --old ata-EXAMPLE_HDD_6TB_S0000002\n  autark8s host replace-drive host-1 --old ata-EXAMPLE_HDD_6TB_S0000002 --apply\n  autark8s host replace-drive host-1 --new ata-EXAMPLE_HDD_6TB_S0000003 --apply",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			p := model.Open(env.Root())
			file, err := p.Host(args[0])
			if err != nil {
				return err
			}
			host, err := file.Read("address", "storage")
			if err != nil {
				return err
			}
			// A fault is refused before the host is asked anything.
			held, err := ansible.Hold(env, p, args, false)
			if err != nil {
				return err
			}
			report.Elsewhere(cmd.ErrOrStderr(), p)
			session := interact.New(cmd)
			replacement := driveReplacement{env: env, host: host, held: held, out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr()}
			if cmd.Flags().Changed("old") {
				return replacement.takeOut(cmd.Context(), session, old)
			}
			if cmd.Flags().Changed("new") {
				return replacement.fill(cmd.Context(), session, fresh)
			}
			if session.ApplyGiven() {
				return errors.New("--apply needs --old or --new: with no drive named there is nothing to change")
			}
			_, err = replacement.play(cmd.Context(), true, nil)
			return err
		},
	}
	cmd.Flags().StringVar(&old, "old", "", "the drive to take out, by its id in the host file")
	cmd.Flags().StringVar(&fresh, "new", "", "the drive to erase and fill, by its name in /dev/disk/by-id on the host")
	cmd.MarkFlagsMutuallyExclusive("old", "new")
	interact.AddApply(cmd)
	return cmd
}

// driveReplacement runs the steps that replace a drive of one host.
type driveReplacement struct {
	env  tool.Env
	host topology.Host
	// held is what every play uses of the project.
	held        ansible.Held
	out, errOut io.Writer
}

// drivePlan is what the playbook decided.
type drivePlan struct {
	Lines    []string      `json:"lines"`
	Refusals []string      `json:"refusals"`
	TakeOut  *driveTakeOut `json:"take_out"`
	Fill     *driveFill    `json:"fill"`
	// The rest is set with Fill.
	Steps []string `json:"steps"`
	// Left is Steps without a boot loader that stays different, which End tells of.
	Left      []string `json:"left"`
	Comparing string   `json:"comparing"`
	Copying   []string `json:"copying"`
	End       []string `json:"end"`
	Lost      []string `json:"lost"`
	// Waiting names the array whose copy has to end before the next step.
	Waiting string `json:"waiting"`
	// Again is true once a round of this run has written the boot loader.
	Again bool `json:"again"`
}

// printable makes each text of p that is shown one line. What the next run compares with the host, the drives, stays as it is.
func (p *drivePlan) printable() {
	p.Comparing = printable.Text(p.Comparing)
	for _, texts := range [][]string{p.Lines, p.Refusals, p.Left, p.Copying, p.End, p.Lost} {
		for i, text := range texts {
			texts[i] = printable.Text(text)
		}
	}
}

type driveFill struct {
	Good shownDrive `json:"good"`
	New  shownDrive `json:"new"`
	// Erases is false when what is left only adds to the drive, or waits.
	Erases bool `json:"erases"`
	// Drives are the two that the host file has for the system.
	Drives []string `json:"drives"`
}

func (f driveFill) question(host string) string {
	if f.Erases {
		return fmt.Sprintf("erase %s on %s, and fill it from %s?", f.New.ID, host, f.Good.ID)
	}
	return fmt.Sprintf("go on filling %s on %s from %s? Nothing is erased", f.New.ID, host, f.Good.ID)
}

// replaced is the drive of the host file that is not copied from.
func (f driveFill) replaced() string {
	if f.Drives[0] == f.Good.ID {
		return f.Drives[1]
	}
	return f.Drives[0]
}

type driveTakeOut struct {
	Good  shownDrive        `json:"good"`
	Old   shownDrive        `json:"old"`
	Steps []json.RawMessage `json:"steps"`
}

type shownDrive struct {
	ID string `json:"id"`
	// Disk is nil for a drive that is gone from the server.
	Disk *shownDisk `json:"disk"`
}

// shownDisk is the drive itself: the playbook writes to no other than the one that was shown.
type shownDisk struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Diskseq int64  `json:"diskseq"`
	Serial  string `json:"serial"`
}

func (d shownDrive) serial() string {
	if d.Disk == nil || d.Disk.Serial == "" {
		return d.ID
	}
	return fmt.Sprintf("%s (%s)", printable.Text(d.Disk.Serial), d.ID)
}

// takeOut shows what taking old out does, does it on the person's yes, and says which drive to have swapped.
func (r *driveReplacement) takeOut(ctx context.Context, session *interact.Session, old string) error {
	proof, err := prove.MirrorStays(ctx, r.env, r.host, old)
	if errors.Is(err, prove.ErrNoAnswer) {
		return fmt.Errorf("%s does not answer: one of its drives may not answer any more. Nothing was changed, and nothing could be checked, "+
			"not even that %s is the failed drive. Look at its serial again, switch the server off, have that drive taken out and kept, and give the same command again", r.host.Name, old)
	}
	if err != nil {
		return err
	}
	vars := map[string]any{"replace_drive_old": old, "replace_drive_proof": proof}
	unchanged := watch(session, r.held)
	plan, err := r.play(ctx, true, vars)
	if err != nil {
		return err
	}
	if plan.TakeOut == nil {
		return errors.New("the playbook did not say what it would do")
	}
	if len(plan.TakeOut.Steps) > 0 {
		yes, err := session.Confirm(fmt.Sprintf("take %s out of use on %s?", old, r.host.Name), "nothing changed")
		if err != nil || !yes {
			return err
		}
		if err := unchanged(); err != nil {
			return err
		}
		if err := r.takeOutShown(ctx, *plan.TakeOut, vars); err != nil {
			return err
		}
	}
	return r.sayWhatToSwap(ctx, *plan.TakeOut)
}

// takeOutShown takes the drive out of its arrays, as it was shown.
func (r *driveReplacement) takeOutShown(ctx context.Context, shown driveTakeOut, vars map[string]any) error {
	vars["replace_drive_shown"] = shown
	_, err := r.play(ctx, false, vars)
	r.sayIfCutOff(ctx, err, "takes out only what is still in an array")
	return err
}

// fill shows what filling the new drive does, does it on the person's yes, and stays until the system is copied.
func (r *driveReplacement) fill(ctx context.Context, session *interact.Session, fresh string) error {
	vars := map[string]any{"replace_drive_new": fresh}
	unchanged := watch(session, r.held)
	plan, err := r.play(ctx, true, vars)
	if err != nil {
		return err
	}
	if plan.Fill == nil {
		return errors.New("the playbook did not say what it would do")
	}
	var proof prove.Stays
	if plan.Comparing == "" {
		if proof, err = r.proveGood(ctx, *plan.Fill); err != nil {
			return err
		}
	}
	if len(plan.Steps) > 0 {
		yes, err := session.Confirm(plan.Fill.question(r.host.Name), "nothing changed")
		if err != nil || !yes {
			return err
		}
		if plan, err = r.waitForComparison(ctx, plan, vars, &proof); err != nil {
			return err
		}
		if err := unchanged(); err != nil {
			return err
		}
		if plan, err = r.fillRounds(ctx, *plan.Fill, proof, vars); err != nil {
			return err
		}
		if len(plan.Left) > 0 {
			return fmt.Errorf("%s changed at the end of the run, and this is left to do: %s. Don't reboot it, and give the same command again", r.host.Name, strings.Join(plan.Left, ", "))
		}
	}
	fmt.Fprintln(r.out, "\n"+strings.Join(plan.End, "\n"))
	if len(plan.Lost) > 0 {
		return fmt.Errorf("the copy is not whole: %s can't be read on %s, and that data is lost. The rest was copied", strings.Join(plan.Lost, ", "), plan.Fill.Good.ID)
	}
	return nil
}

// proveGood asks whether the drive that is copied from can start the host.
func (r *driveReplacement) proveGood(ctx context.Context, fill driveFill) (prove.Stays, error) {
	proof, err := prove.MirrorFills(ctx, r.env, r.host, fill.replaced())
	if err != nil || proof.Passed {
		return proof, err
	}
	refused := fmt.Errorf("refused, and nothing was changed:\nnothing shows that %s can start from %s: %s", r.host.Name, fill.Good.ID, proof.Said)
	if proof.Boot {
		return proof, fmt.Errorf("%w. Put the boot loader on that drive, as %s#the-boot-loader-on-the-drive-that-stays says, and give the same command again", refused, replaceDriveByHand)
	}
	return proof, refused
}

// waitForComparison waits until the host has compared its two drives after a crash: before that the proof can't be asked.
func (r *driveReplacement) waitForComparison(ctx context.Context, plan drivePlan, vars map[string]any, proof *prove.Stays) (drivePlan, error) {
	if plan.Comparing == "" {
		return plan, nil
	}
	shown, said := *plan.Fill, ""
	for plan.Comparing != "" {
		if plan.Comparing != said {
			said = plan.Comparing
			fmt.Fprintf(r.out, "The server still compares its two drives: %s\n", said)
		}
		select {
		case <-ctx.Done():
			return plan, ctx.Err()
		case <-time.After(10 * time.Second):
		}
		var err error
		if plan, err = r.playQuietly(ctx, true, vars); err != nil {
			return plan, err
		}
	}
	plan.Fill = &shown
	var err error
	*proof, err = r.proveGood(ctx, shown)
	return plan, err
}

// fillRounds runs the playbook until no copy holds up a step. Each round reads the host again and goes on where it is.
func (r *driveReplacement) fillRounds(ctx context.Context, shown driveFill, proof prove.Stays, vars map[string]any) (drivePlan, error) {
	vars["replace_drive_proof"], vars["replace_drive_shown"] = proof, shown
	plan, err := r.play(ctx, false, vars)
	said := ""
	for err == nil && plan.Waiting != "" {
		vars["replace_drive_again"] = plan.Again
		if now := strings.Join(append(plan.Copying, plan.Comparing), ", "); now != said {
			said = now
			fmt.Fprintf(r.out, "Being copied: %s\n", strings.TrimSuffix(now, ", "))
		}
		plan, err = r.playQuietly(ctx, false, vars)
	}
	if err == nil && plan.Fill == nil {
		err = errors.New("the playbook did not say what is left")
	}
	r.sayIfCutOff(ctx, err, "erases nothing that was copied")
	return plan, err
}

// sayIfCutOff says that the same command goes on, when err is from an interrupted run or a lost host and not from a step that failed.
func (r *driveReplacement) sayIfCutOff(ctx context.Context, err error, again string) {
	var exit *exec.ExitError
	if ctx.Err() != nil || errors.As(err, &exit) && exit.ExitCode() == unreachable {
		fmt.Fprintf(r.errOut, "\nThe run was cut off. Once %s answers, give the same command again: it goes on where it was, and %s.\n", r.host.Name, again)
	}
}

// sayWhatToSwap asks the proof once more, and only then names the drive to have swapped.
func (r *driveReplacement) sayWhatToSwap(ctx context.Context, done driveTakeOut) error {
	var said bytes.Buffer
	if err := prove.Mirror(ctx, r.env, r.host, done.Old.ID, &said, &said); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("do not have a drive swapped: nothing shows that %s can start from %s alone: %s", r.host.Name, done.Good.ID, strings.TrimSpace(said.String()))
	}
	fmt.Fprintf(r.out, "\n%s is out of use, and %s can start without it.\n", done.Old.ID, r.host.Name)
	if done.Old.Disk == nil {
		fmt.Fprintf(r.out, "Have swapped:  %s, which is already gone from the server\n", done.Old.serial())
	} else {
		fmt.Fprintf(r.out, "Have swapped:  serial %s\n", done.Old.serial())
	}
	fmt.Fprintf(r.out, "Has to stay:   serial %s\n", done.Good.serial())
	fmt.Fprintf(r.out, "Once it is swapped, this names the new drive: autark8s host replace-drive %s\n", r.host.Name)
	return nil
}

// play runs the playbook, prints what it decided, and returns it.
func (r *driveReplacement) play(ctx context.Context, check bool, vars map[string]any) (drivePlan, error) {
	plan, err := r.playTo(ctx, check, vars, r.out, r.errOut)
	if check && plan.Lines != nil {
		fmt.Fprintln(r.out, strings.Join(plan.Lines, "\n"))
	}
	return plan, err
}

// playQuietly runs the playbook, and prints its output only when it fails.
func (r *driveReplacement) playQuietly(ctx context.Context, check bool, vars map[string]any) (drivePlan, error) {
	var said bytes.Buffer
	plan, err := r.playTo(ctx, check, vars, &said, &said)
	if err != nil && ctx.Err() == nil {
		_, _ = r.errOut.Write(said.Bytes())
	}
	return plan, err
}

func (r *driveReplacement) playTo(ctx context.Context, check bool, vars map[string]any, out, errOut io.Writer) (drivePlan, error) {
	folder, err := os.MkdirTemp("", "autark8s-replace-drive.")
	if err != nil {
		return drivePlan{}, err
	}
	defer os.RemoveAll(folder)
	reportFile := filepath.Join(folder, "report.json")
	given := map[string]any{"replace_drive_report": reportFile}
	for name, value := range vars {
		given[name] = value
	}
	extra, err := json.Marshal(given)
	if err != nil {
		return drivePlan{}, err
	}
	// Ansible templates none of the strings below !unsafe, and what the host answered is among them.
	varsFile := filepath.Join(folder, "vars.yaml")
	if err := os.WriteFile(varsFile, append([]byte("!unsafe "), extra...), 0600); err != nil {
		return drivePlan{}, err
	}
	hosts := []string{r.host.Name}
	run := ansible.Play{Playbook: "replace_drive", Hosts: hosts, Inventory: r.held.Inventory, Check: check, Args: []string{"-e", "@" + varsFile}}
	played := ansible.Run(ctx, ansible.KeepAlive(r.env, 10, 4), run, out, errOut)
	raw, err := os.ReadFile(reportFile)
	if played != nil && os.IsNotExist(err) {
		return drivePlan{}, played
	}
	if err != nil {
		return drivePlan{}, err
	}
	var plan drivePlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return drivePlan{}, errors.Join(played, err)
	}
	plan.printable()
	if len(plan.Refusals) > 0 {
		said := "refused, and nothing was changed"
		if !check {
			said = "stopped"
		}
		return plan, fmt.Errorf("%s:\n%s", said, strings.Join(plan.Refusals, "\n"))
	}
	return plan, played
}
