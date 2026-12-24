# Design

Status: approved 2026-12-24

The problem is in [#1171](https://github.com/a-h-i/autark8s/issues/1171). Why it is built this way is in [decisions.md](decisions.md), and what was run in [findings.md](findings.md).

## Goals

- After a sync that ended well, each VM's config ISO holds the config of the plan that was approved. An edit made after the plan waits for the next sync, as it does for everything else. This holds when syncs of a cluster run one at a time, the state is intact, and nobody changes the volumes on the host by hand while a sync applies.
- Any install after that uses it: a new system disk, or a `talosctl reset` that wipes STATE.
- A config change does not restart a VM, and the plan after it is empty.
- A sync that stopped can be run again, with the same config or another, and ends with the right VM. What it can't see is in [What the plan does not promise](#what-the-plan-does-not-promise).

## The change

It is in `tofu/modules/talos-vm`:

1. **The provider makes the ISO's volume empty.** `libvirt_volume.config_iso` gets a fixed `capacity` of 512 KiB and no `create`. A config change never replaces it.
2. **One step builds the ISO and writes it into that volume.** `terraform_data.config_iso` is replaced when the config's hash or the volume's ID changes. Only those two are in the state.
3. **The domain waits for that step** (`depends_on`), so OpenTofu never starts a VM before its ISO is written.

**What the step does,** and any failure fails the apply:

1. **On the workstation:** builds the ISO in a folder of its own, made for this run in the build folder and removed at the end. An ISO over 512 KiB is refused. The config is out of the environment before `ssh` or `virsh` runs.
2. **On the host:** takes the whole ISO on standard input into a file in `/dev/shm`, which only the user of the connection can read, and compares its sha256. A part of an ISO stops here, with the volume untouched. The file goes at the end, and is in memory if the host crashes first.
3. **If the VM may still hold a deleted volume,** fails and says that the VM must be restarted ([how it tells](#a-volume-that-is-gone-under-a-running-vm)). Nothing is written.
4. **Writes the volume** with `virsh vol-upload`, reads as many bytes back and compares the sha256.

**Why no restart is needed:** `vol-upload` writes into the file that QEMU holds open. A replaced volume is a new file, which a running VM does not see.

## How the host is reached

`virsh` always runs on the host, with `qemu:///system`. The topology module's `hosts` output has `libvirt_uri` already. `cluster-host` adds it to its `host` type and hands it on. A project's own files do not change.

| `libvirt_uri`                                                                                                                            | How the step runs                                                                                           |
| ---------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `qemu:///system`                                                                                                                         | directly on the workstation                                                                                 |
| `qemu+ssh://[<user>@]<host>[:<port>]/system`                                                                                             | `ssh` with the user and the port                                                                            |
| the same with `keyfile`, `knownhosts`, or both                                                                                           | `ssh` with that key and that known hosts file; a leading `~/` is the home folder, as the provider has it    |
| anything else, such as `socket`, a password, `%`, `$`, no host, a host that starts with `-`, or an option that turns host key checks off | **the plan fails** and names the host file's field: a variable's `validation`, so nothing was built or sent |

- **`socket` is refused and not passed on:** the host schema allows any query, and an ignored socket would write a node's secrets into a volume of the same name on another daemon.
- **No value goes into shell text.** The script gets its values as quoted environment variables, where `iso.tf:17` interpolates paths and the VM's name today. What crosses `ssh` is quoted for the host's shell.

## A sync that stopped

The module repairs it, in the one plan. `cluster sync` needs no code for it. Each row was [run](findings.md#a-sync-that-stopped):

| What stopped the sync                                           | The next sync                                              |
| --------------------------------------------------------------- | ---------------------------------------------------------- |
| The ISO was written and the VM's first start failed             | writes the ISO if the config changed, then makes the VM    |
| Writing the ISO failed; same config, or another                 | builds and writes it again: OpenTofu marks the step failed |
| The volume is gone from the host, and the VM is off or gone too | makes the volume, writes the ISO, starts the VM            |

The first row is the blocker of [the second review](https://github.com/a-h-i/autark8s/pull/1181#issuecomment-8018696419).

### A volume that is gone under a running VM

Someone deleted the ISO's volume on the host by hand. The sync makes the volume again, but QEMU still reads the deleted file, so a reset would boot the old config. The sync has to say so and not end well ([run](findings.md#a-volume-deleted-under-a-running-vm)).

**How the step tells.** A volume that has an ISO label is written. For an empty one, the VM's state and the volume's owner decide:

| The VM                                                                       | The owner          | The step |
| ---------------------------------------------------------------------------- | ------------------ | -------- |
| not there, or `shut off`                                                     | any                | writes   |
| `running`                                                                    | `qemu`             | writes   |
| `running`                                                                    | root, or not known | fails    |
| any other state, such as `paused` or `in shutdown`, or a state it can't read | any                | fails    |

- **Why the owner:** the provider makes a volume empty and as root's, and libvirt gives it to `qemu` when a VM is started with it. So after a restart the same empty volume passes.
- **Only `shut off` counts as off.** A paused VM is the same QEMU process with the deleted file open. If the step wrote for it, the VM would resume with the old ISO, and no later sync would see it.
- **A VM that is not there is told from a failed lookup:** `virsh domstate` ends with 1 for both. The VM is not there only when `virsh list --all --name` succeeds and does not name it.
- **What it rests on:** libvirt sets the owner of a VM's files, which is its default and which our playbooks leave alone, and nothing but this VM opens the volume. Another VM started with it would change its owner too.
- **No root is needed:** all of it comes from `virsh`.
- **What the message says:** that `<vm>` must be restarted, and why; `virsh shutdown <vm>` on its host, wait until `virsh domstate <vm>` says `shut off`, then the sync again, which writes the ISO and starts the VM; and that a reboot of the node is not enough, since QEMU goes on running.
- **Until then,** each sync fails with the same message, and the changes to the cluster's nodes wait ([what waits](#a-step-that-fails-holds-back-the-nodes)).
- **After the restart,** the next sync writes the ISO, whether the VM was only shut down or was started again by hand. Its next plan is empty.
- **What it can't see:** a volume that someone deleted and filled by hand.
- **A changed pool** is not this case: the pool is always `images` (`tofu/modules/topology/outputs.tf`), and another one would change the domain, which restarts the VM.

### A step that fails holds back the nodes

Each `talos_machine` waits for every VM of the cluster (`tofu/modules/talos-cluster/main.tf`, `terraform_data.vms`), and each VM now waits for its ISO. So when one ISO can't be written, whatever the reason, the sync is applied in part ([run](findings.md#one-step-fails-with-stand-ins)):

- **What waits:** every pending `talos_machine`, so no running node gets a new config or Talos version from this sync.
- **What may go ahead:** the other VMs. Their ISOs may be written, and those VMs made or started. One that installs then, on a new disk or after a reset, comes up on the new config. DNS changes come before OpenTofu's apply, so they are done.
- **The next good sync** of the same config does the rest.
- **After going back to the old config instead,** the next good sync puts the old config into the ISOs again. But a node that installed in between stays on the new one: its `talos_machine` was never applied, so the state still has the old config, and the plan shows nothing for that node. The adopter checks, on each node that installed since the failed sync, a value that the change had set. A `talosctl reset` of a node that has the new one installs the old config from its ISO.

This is the right way round: a node's ISO is written before the node gets the config, so the ISO is never the older of the two after a sync that ended well.

## What the plan does not promise

OpenTofu compares the config with its state, not with the host. In these cases the state can be wrong about an ISO:

| Case                                                                                             | What is left                                                                                                                                                                    | How likely                                               | What repairs it                                                  |
| ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- | ---------------------------------------------------------------- |
| The host crashes during its own copy into the volume                                             | a mix of two ISOs. The apply fails. A VM that starts with the host and installs then can read the mix, or wait                                                                  | about 400 KB, copied on the host itself                  | the next sync, by itself                                         |
| The apply is killed after a write and before the state is saved                                  | config B in the volume and A in the state. The next sync writes the right ISO, unless git went back to exactly A: then the plan is empty ([run](findings.md#the-state-is-lost)) | a `kill -9` or a crash of the workstation, then a revert | the next config change, or the command below                     |
| The host loses power just after a sync that ended well                                           | possibly the old ISO: the read-back can come from memory (by reading)                                                                                                           | within seconds of the write                              | the next config change, or the command below                     |
| Someone changes a volume on the host by hand: deletes it while a sync applies, or writes into it | a sync that ended well, with no volume or another ISO                                                                                                                           | a hand on the host                                       | the next sync for a deleted one; the command below for the other |
| Two syncs of one cluster at the same time                                                        | the ISO of one and the state of the other                                                                                                                                       | the CLI has no state lock, for anything it applies       | run one sync at a time; then the command below                   |

**The command** is `autark8s cluster tofu <cluster> -- apply` with `-replace` on that VM's `terraform_data.config_iso`. It goes into the module's README with this list. Sync does not look at the host for them ([why](decisions.md#a-sync-does-not-read-what-the-host-holds)).

Two syncs on one workstation can't mix their ISOs, since each run builds in a folder of its own. Today they share one file.

## An adopter who upgrades

- **The first sync writes each VM's ISO once,** also when no config changed. This repairs every ISO that is old today.
- **Its plan shows, per VM,** `terraform_data.config_iso` replaced and `terraform_data.system_disk` destroyed: 1 to add and 2 to destroy. No VM restarts, and no volume or domain is in the plan.
- **After that, each config change** shows 1 to add and 1 to destroy per VM it changes, next to the node's own change.
- **A sync that had stopped before the upgrade** is repaired by the first one after it.
- **Nothing to install and nothing to edit** with a `libvirt_uri` that `host add` wrote: the workstation has `ssh` already, and our playbooks run `virsh` on the host. One with an option that is refused stops at the plan, and the note says so.
- **Upgrade with every node there.** A lost node is replaced before the upgrade or after its first sync, not in it: that sync's plan has an entry for every VM.

## The iteration

### 1. The config ISO follows every config change

- **Outcome:** a node that installs again, for any reason, comes up on the config of the last sync that ended well, and a stopped sync can be run again.
- **Holds:** the change above; the module's README, with [what waits and what may go ahead when an ISO can't be written](#a-step-that-fails-holds-back-the-nodes) and what to check after going back; the pages that say what a sync plans (see Watch); a `Changed` note, area `cluster`, that names the entries of the first sync and the refused options.
- **Tests,** with no stub of `ssh` or `virsh` ([why](decisions.md#the-step-is-tested-in-a-container-not-with-stubs)):
  - **In a container,** a new file `mise-tasks/tests/manage-clusters/write-iso`. The container is an AlmaLinux host with systemd, a real `sshd` and a real libvirt with a pool in a folder, on rootless podman and with no VM ([tried](findings.md#the-step-in-a-container)). The script runs inside it, as workstation and as host, so the tests never touch the user's own `~/.ssh`:
    - each accepted form of `libvirt_uri` writes the ISO: without ssh, and with a user, a port, `keyfile`, `knownhosts`, both, and a leading `~/`;
    - a wrong host key, a volume that is not there and a libvirt that is stopped each fail the step;
    - an input that is cut leaves the volume as it was;
    - a volume that holds other bytes than were sent fails, with its name: another process keeps writing one byte of it;
    - an empty volume is written when the VM is not there.
  - **As a unit test,** whether an empty volume may be written: one function of the VM's state and the volume's owner, through [its cases](#a-volume-that-is-gone-under-a-running-vm): not there, `shut off`, `running` with each owner, `paused`, a failed lookup, an owner that is not known.
  - **In the module's `tofu test`,** each accepted `libvirt_uri` is split into the right parts, and each refused one fails the plan.
  - **In the test of the ISO's build,** which has no stub today: a build folder with a space and shell characters in its path, and an ISO over 512 KiB. It runs on macOS too.
  - **What none of these covers:** a VM in the container, since the image has no QEMU. The VM run shows `running` and `shut off` as libvirt says them. `paused` is only a word in the unit test, and a word the step does not know fails the sync.
- **Builds on [#1263](https://github.com/a-h-i/autark8s/pull/1263),** which is open: `images/alma-test-host`, `tests/scripts/test_host.bash`, and hadolint and the image scan for a `Containerfile`. This iteration adds libvirt, `openssh-clients` and `xorriso` to that image, about 75 MB, and runs `reboot-container` again. If #1263 is not merged when the build starts, the build starts with the module and stacks its pull request on #1263's branch. It does not make a second image or go back to stubs.
- **Proven live on the dev platform, by one VM:** `tests/e2e/run host --keep`, then one control plane VM from the module on one of its AlmaLinux servers, over ssh, from a scratch root without `talos_machine`. That leaves the ISO as the only way for a config to reach a node that installs. "Not restarted" is the same QEMU process ID; the module's `domain_id` output stays the same over a restart. Six results count:
  1. **The upgrade:** installed with the module from `main`, then moved to the new one. The plan is the one above, and the VM has not restarted.
  2. **A config change:** v2 is written and checked under the running VM, which has not restarted, and the next plan is empty.
  3. **A reset:** after `talosctl reset` of STATE the node comes back on v2.
  4. **A new system disk:** only the disk's pool changes, with v2 as it is. The node installs v2.
  5. **A failed write,** made to fail once, and run again with the same config: the ISO is written.
  6. **The volume deleted under the running VM,** twice, each time with the config as it is. The sync makes the volume again and fails with the message. Then:
     - **Started again by hand:** the VM is shut down, `shut off`, and started with the empty volume. The volume's numeric owner is noted before and after the start: root's, then `qemu`'s. The next sync, with v3, writes the ISO without a restart, and a reset brings the node back on v3.
     - **Only shut down:** the next sync writes the ISO and starts the VM, the plan after it is empty, and a reset brings the node back on the current config.
- **Proven live as a whole** by `tests/e2e/run cluster`: the real `cluster sync` makes both nodes of a cluster with the new module.
- **Watch:**
  - `vol-upload` does not shorten the volume, so the check reads only as many bytes as were sent. Older bytes can follow the ISO: never claim that the whole volume is equal.
  - `create` and `capacity` stay under `ignore_changes`: a volume from today's module has a `create`, and its own size.
  - An ISO starts with 32 KiB of zeros, so "empty" is read from the label behind them.
  - macOS has no `sha256sum`, and its `stat` takes other options.
  - OpenTofu hides a provisioner's normal output here, since the config is sensitive, and shows all of it when the step fails, after the whole command. So the command is one short call of the script, and each message says everything by itself.
  - No shell trace, and no `virsh` output on the apply's log but its messages.
  - Pages that list what a sync plans, or tell an adopter when to answer no, have to name the new entry: the control plane runbooks in `docs/runbooks/`, `docs/contributing/dev-platform-tests.md` and the stages in `tests/e2e/`.
  - [The scenarios for replacing a lost control plane](../control-plane-move/iterations/replace-by-sync.md) count six actions that a reader may accept. Without `terraform_data.system_disk` there are five. Whichever of the two is built second brings them in line. They never grow to accept another node's change.

## What each run covers

What no run with a real node has shown yet ([findings](findings.md#not-run)):

| Not run yet                                                       | Covered by                                                                                                                                                 |
| ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A new system disk; so far STATE was wiped only                    | the VM run, result 4                                                                                                                                       |
| The checksum with a running VM and over ssh                       | the VM run, results 2 and 3                                                                                                                                |
| An AlmaLinux host set up by our playbook                          | both runs                                                                                                                                                  |
| The same config again after a failed write; run without Talos     | the VM run, result 5                                                                                                                                       |
| That libvirt on AlmaLinux gives the volume to `qemu` as on Fedora | the VM run, result 6                                                                                                                                       |
| The forms of `libvirt_uri`                                        | the container tests; the runs use the user, `keyfile` and `knownhosts`                                                                                     |
| macOS as the workstation                                          | in part: the `macos` job runs the ISO's build, the unit test and `tofu test`. The container tests skip there, so nothing runs the step's ssh part on a Mac |
| A `paused` VM whose volume was deleted                            | the unit test only                                                                                                                                         |
| A host that can't be reached                                      | nothing: the provider fails before this step, as today                                                                                                     |
| A crash of the host during the copy, and two syncs at once        | nothing: [not promised](#what-the-plan-does-not-promise)                                                                                                   |

## What falls away, and what remains

**Of the earlier plan, these are gone:**

- **The upload that follows the build:** the volume is not replaced any more.
- **The build folder named after the config's hash.** It let a retried sync find its own file and no older one. Build and write are now one step, so no retry reads a file that another sync left.
- **The iteration in `cluster sync`** that read the state and passed `-replace`. What it was for remains, and the module does it: see [A sync that stopped](#a-sync-that-stopped).

**These cases remain:**

- **A volume file deleted with `rm`:** the plan fails until `virsh pool-refresh images` on the host. The volume is then gone as after `virsh vol-delete`, and the sync says what to do.
- **A volume on the host that is not in the state:** each sync fails and says that the volume exists. The way out is to delete it on the host. Making the volume no longer uploads anything, so a cut transfer can't cause this any more.
- **A config that keeps the sync from reaching the node:** a corrected one does not reach the running node either. Its ISO is right, so a reset or a new disk is enough.

The module's README gets these in "Known gaps".

## Calls made without the maintainer

1. One iteration in place of two, since the module alone repairs a stopped sync.
2. The volume is made empty by the provider. Today it needs a built file, which is how a retry could miss it.
3. 512 KiB, checked against the real ISO. An ISO is about 370 KiB more than its config, so there is room for a config of about 140 KiB; the spike's was 20 KiB.
4. `terraform_data.system_disk` goes. It only told the build that the disk was new, and the ISO is now right before that.
5. A `libvirt_uri` with an option that the step can't honour fails the plan, also where the provider would accept it. `host add` writes none.

## Left to the builder

Whether the write is a script of its own or part of `build-iso.sh`, and whether the VM run becomes a script that can run again.
