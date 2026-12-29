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
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/ansible"
	"github.com/a-h-i/autark8s/cli/internal/prove"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const replaceDriveProcedure = "https://autark8s.org/docs/latest/procedures/replace-a-mirrored-drive/"

func replaceDriveCommand() *cobra.Command {
	var old string
	cmd := &cobra.Command{
		Use:   "replace-drive <host>",
		Short: "Take a failed drive of a mirrored system out of use",
		Long: "For a host whose `storage.system.on` names an array of two drives. With no flag it only looks: it prints the drives and arrays, and the next command.\n\n" +
			"`--old <drive id>` takes that drive out of every array, so that it can be swapped. The drive may already be gone from the server. " +
			"First it shows which drive goes, which one stays and what would be done; in a terminal it then asks, outside one it changes the host only with `--apply`. " +
			"It refuses unless the other drive has a whole copy of every array and can start the host. " +
			"At the end it prints the serial of the drive to have swapped, and of the one that must stay.\n\n" +
			"The command never picks a drive. Given again after an interruption, it goes on where it was. " +
			"The new drive is then filled as " + replaceDriveProcedure + " says, from step 3 on.",
		Example:           "  autark8s host replace-drive host-1\n  autark8s host replace-drive host-1 --old ata-EXAMPLE_HDD_6TB_S0000002\n  autark8s host replace-drive host-1 --old ata-EXAMPLE_HDD_6TB_S0000002 --apply",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			if err := checkHosts(env.Root(), args); err != nil {
				return err
			}
			session := interact.New(cmd)
			replacement := driveReplacement{env: env, host: args[0], out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr()}
			if cmd.Flags().Changed("old") {
				return replacement.takeOut(cmd.Context(), session, old)
			}
			if session.ApplyGiven() {
				return errors.New("--apply needs --old: with no drive named there is nothing to change")
			}
			_, err = replacement.play(cmd.Context(), true, nil)
			return err
		},
	}
	cmd.Flags().StringVar(&old, "old", "", "the drive to take out, by its id in the host file")
	interact.AddApply(cmd)
	return cmd
}

// driveReplacement runs the steps that replace a drive of one host.
type driveReplacement struct {
	env         tool.Env
	host        string
	out, errOut io.Writer
}

// drivePlan is what the playbook decided.
type drivePlan struct {
	Lines    []string      `json:"lines"`
	Refusals []string      `json:"refusals"`
	TakeOut  *driveTakeOut `json:"take_out"`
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
	return fmt.Sprintf("%s (%s)", d.Disk.Serial, d.ID)
}

// takeOut shows what taking old out does, does it on the person's yes, and says which drive to have swapped.
func (r driveReplacement) takeOut(ctx context.Context, session *interact.Session, old string) error {
	proof, err := prove.MirrorStays(ctx, r.env, r.host, old)
	if errors.Is(err, prove.ErrNoAnswer) {
		return fmt.Errorf("%s does not answer: one of its drives may not answer any more. Nothing was changed, and nothing could be checked, "+
			"not even that %s is the failed drive. Look at its serial again, switch the server off, have that drive taken out and kept, and give the same command again", r.host, old)
	}
	if err != nil {
		return err
	}
	vars := map[string]any{"replace_drive_old": old, "replace_drive_proof": proof}
	plan, err := r.play(ctx, true, vars)
	if err != nil {
		return err
	}
	if plan.TakeOut == nil {
		return errors.New("the playbook did not say what it would do")
	}
	if len(plan.TakeOut.Steps) > 0 {
		yes, err := session.Confirm(fmt.Sprintf("take %s out of use on %s?", old, r.host), "nothing changed")
		if err != nil || !yes {
			return err
		}
		vars["replace_drive_shown"] = plan.TakeOut
		if _, err := r.play(ctx, false, vars); err != nil {
			return err
		}
	}
	return r.sayWhatToSwap(ctx, *plan.TakeOut)
}

// sayWhatToSwap asks the proof once more, and only then names the drive to have swapped.
func (r driveReplacement) sayWhatToSwap(ctx context.Context, done driveTakeOut) error {
	var said bytes.Buffer
	if err := prove.Mirror(ctx, r.env, r.host, done.Old.ID, &said, &said); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("do not have a drive swapped: nothing shows that %s can start from %s alone: %s", r.host, done.Good.ID, strings.TrimSpace(said.String()))
	}
	fmt.Fprintf(r.out, "\n%s is out of use, and %s can start without it.\n", done.Old.ID, r.host)
	if done.Old.Disk == nil {
		fmt.Fprintf(r.out, "Have swapped:  %s, which is already gone from the server\n", done.Old.serial())
	} else {
		fmt.Fprintf(r.out, "Have swapped:  serial %s\n", done.Old.serial())
	}
	fmt.Fprintf(r.out, "Has to stay:   serial %s\n", done.Good.serial())
	fmt.Fprintf(r.out, "Then go on at step 3 of %s\n", replaceDriveProcedure)
	return nil
}

// play runs the playbook, prints what it decided, and returns it.
func (r driveReplacement) play(ctx context.Context, check bool, vars map[string]any) (drivePlan, error) {
	folder, err := os.MkdirTemp("", "autark8s-replace-drive.")
	if err != nil {
		return drivePlan{}, err
	}
	defer os.RemoveAll(folder)
	report := filepath.Join(folder, "report.json")
	given := map[string]any{"replace_drive_report": report}
	for name, value := range vars {
		given[name] = value
	}
	extra, err := json.Marshal(given)
	if err != nil {
		return drivePlan{}, err
	}
	run := ansible.Play{Playbook: "replace_drive", Hosts: []string{r.host}, Check: check, Args: []string{"-e", string(extra)}}
	played := ansible.Run(ctx, r.env, run, r.out, r.errOut)
	raw, err := os.ReadFile(report)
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
	if check {
		fmt.Fprintln(r.out, strings.Join(plan.Lines, "\n"))
	}
	if len(plan.Refusals) > 0 {
		return plan, fmt.Errorf("refused, and nothing was changed:\n%s", strings.Join(plan.Refusals, "\n"))
	}
	return plan, played
}
