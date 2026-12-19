# Step 10, second stage: the small project's host is installed on the dev platform

Status: approved 2026-12-19

The lines this serves: [README.md](../README.md), step 10. Size: ordinary to large. One pull request.

## Outcome

`tests/e2e/run host` installs the small fixture's host on a dev platform server, with one command, on the test rig and on a workstation. A change to the host collection, the install or the CLI's host commands is then proven on a real install before it merges, and a contributor who needs a host for a proof of their own keeps the one the run made.

## Read first

- [findings.md](../findings.md), "A cluster on two dev platform hosts": the path this stage automates, its timings and its faults. It ran at rc.4; `main` has moved.
- [decisions.md](../decisions.md): "A host install on the dev platform uses the serial console", and the entries on a namespace's ranges.
- `tests/e2e/run`, `tests/e2e/lib.sh` and `tests/scripts/e2e-run.bats`: the `services` stage this one follows.
- `dev-platform/tests/lib/server.json`: a server's description.
- [docs/contributing/dev-platform-tests.md](../../../../docs/contributing/dev-platform-tests.md) and [live-proofs.md](../../../../docs/contributing/live-proofs.md).
- The runbooks an adopter follows for a new host, in [docs/runbooks/](../../../../docs/runbooks/README.md): the stage runs those commands and no others.

## Files

| File                                | Responsible for                                                    |
| ----------------------------------- | ------------------------------------------------------------------ |
| `tests/e2e/run`, `tests/e2e/lib.sh` | the `host` stage: its steps, judgements, `--break` and `--keep`    |
| `tests/e2e/` (new files as needed)  | the server's description for the small host                        |
| `fixture-projects/small/`           | only what the stage needs changed in the fixture, and its README   |
| `tests/scripts/e2e-run.bats`        | the stage's argument handling and refusals, without a dev platform |
| pages                               | below                                                              |

## Steps

1. **Run the path by hand first,** on the test rig, from `main`: a namespace in a documentation range, one server for `small-host`, the host described from the server, installed, unlocked and configured, with the adopter's commands. Write down each command, how long it took, and each place the path needs something the runbooks do not say. This is the stage's specification; a fault of the platform found here is reported, not worked around in silence.
2. **The stage.** `tests/e2e/run host` does `services` first, then: makes the server from a description that matches the fixture's host (memory, CPUs, drives); reads its hardware into the copy with the CLI, replacing the fixture's stand-in drive; installs the host; unlocks it; configures it. Every step is the adopter's command. It prints the time each step took.
3. **Judgements,** each of which can fail, with a `--break` that shows it:
   - `install`: the host answers on SSH as the installed system, with the host key the install recorded, and its data is on encrypted storage as the host file says.
   - `configure`: a second `host configure` changes nothing.
   - `trust`: the host reaches the namespace's S3 service over HTTPS with the certificate checked, through the project's `trust.roots`; with the root cut short it does not.
   - `vms`: the host is ready to run a VM: its libvirt answers the project's `libvirt_uri` form, and the volume group for VMs exists.
4. **Cleanup and `--keep`.** Every exit removes the server, the namespace and the copy. `--keep` leaves them and prints how to reach the host and how to remove everything. A second run beside a kept one works.
5. **The refusals.** Before anything is made: not enough free memory or disk for the server, a dev platform too old for what the stage needs, a session without the group. Each says what to do.
6. **The pages.** `docs/contributing/dev-platform-tests.md`: the `host` stage, what it proves and not, how long it takes, how to keep the host for a proof of your own. `live-proofs.md`: the row for a change to the host collection or the install. `testing.md` if a line becomes wrong. The plan's README row for step 10.
7. **The live proof,** under "Proven live:": a full run on the test rig with its timings, each `--break`, and a `--keep` run with the host reached afterwards and then removed.

## What could bite

- **The spike's faults may still hold on `main`:** a namespace in a private range is blocked by the host's firewall; the recorded host key and the libvirt provider; `autark8s-ansible` exiting 0 when the inventory fails. Step 1 says which do. One that does is reported to the lead with its evidence, as an issue text for the maintainer, and the stage uses the smallest stand-in until it is fixed, named in the script and the page.
- **The fixture's host file has a stand-in drive and an address in a documentation range.** The stage writes the real ones into the copy, never into the fixture.
- **The passphrase.** The fixture's key and secrets are test values (`AGENTS.md`); the unlock uses them. Nothing is printed.
- **Time.** An install took about 11.5 minutes and a configure about 4.5 at rc.4. The stage is not for every change; the page says for which.
- **Memory.** The host is 8 GiB; the test rig runs other sessions' work. Step 5.
- **Other sessions.** Nothing here reloads firewalld, restarts Docker or touches `br_netfilter`; if the path needs it, stop and ask the lead.

## Where it will be described

`docs/contributing/dev-platform-tests.md`. The plan folder's README keeps the row; this file goes when the stage merges.

## Out of scope

The `cluster` stage; a second host and a vSwitch; a LUKS mirror on two drives (a contributor changes the kept copy for that; say how on the page if it is one line); running in CI; changes to the dev platform's own code.
