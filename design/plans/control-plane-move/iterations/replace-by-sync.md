# Iteration: replace a lost control plane with a plain sync

Status: draft

## Outcome

A cluster of three lost one control plane's VM and system disk. Its reader checks the case, runs `cluster sync`, reads the plan, types `yes`, and has three control planes again under the same names. Nothing is removed from etcd by hand and the topology is not edited.

**Why:** the published page takes six commands and a topology change to do what one sync did in four runs out of four.

## Words

- **The lost one:** the control plane whose VM and system disk are both gone from a host that answers.
- **The survivors:** the other two.
- **The page's check:** what the page has the reader run before the sync.
- **Stop:** the reader answers no or goes no further, changes nothing, and is told what to do next.
- **Break:** what the stage does wrong on purpose, to show that a judgement can fail.

**Read one by one:** 2, 3, 4 and 6. In each, a wrong step loses data or splits the cluster.

## The replacement

**1. The lost one is replaced, whichever it is.**

- **Given** three control planes, and one lost: the first by name or the last, etcd's leader or not (four cases),
- **when** the operator follows the page and types `yes` at sync's prompt,
- **then**:
  - etcd has three voting members, each answers by itself, and all name the same leader;
  - the lost one's old member is gone, and a new member has its hostname and address;
  - every node is `Ready`, every Flux layer is ready, and every pod is ready for a minute with no container restarting;
  - an object made just before the loss is there, with the same identity;
  - the API answers at each host, and a write made every two seconds never fails for longer than 30 seconds;
  - a second sync changes nothing, and the proxies were not configured again.
- **Breaks:** the object is deleted before it is read again; the new control plane is paused before the members are asked; the worker's size is changed before the second sync.

**2. The check stops a cluster that has no leader.** Sync also runs without quorum and says nothing: the new VM only waits.

- **Given** one control plane lost and a second one paused,
- **when** the operator runs the page's check,
- **then** it names no leader, the page sends them to the entry page, and no sync is run.
- **Break:** the second one is not paused.

**3. The check stops a loss that is not whole.**

- **Given** one of: the VM is gone and its system disk is left; the VM is there and its system disk is gone; the VM is shut off with its disk; the host does not answer,
- **when** the operator runs the page's check,
- **then** it names what is left, and the page says to keep every disk, change nothing and ask for help.
- **Break, one for each of the first three:** the whole VM and disk are removed instead, so the check passes where the stage wants a stop.

**4. The plan holds only the lost one, or the reader answers no.**

- **Given** a passed check,
- **when** the operator reads sync's plan,
- **then** they answer yes only when it creates the lost one's VM and volumes on its own host, replaces or changes the `terraform_data` entries of that VM, changes `terraform_data.vms` in place, and holds nothing else. Any line for `talos_cluster`, any Talos machine, another node, a host or DNS means no.
- **Shown on real plans, none applied:** `talos_cluster` tainted; a survivor's VM tainted; a survivor's vCPUs changed in the topology. Each time the page's rule names the line.
- **Break:** the taint or the change is left out; the rule names nothing where the stage wants it to.

**5. A change waiting in the project stops the reader, and there is a way on.**

- **Given** a machine config change committed and not yet applied, and a control plane lost,
- **when** the operator reads the plan,
- **then** it shows Talos machines changing, and they answer no. The page has them check out what was last applied, sync again, read a plan as in 4, and bring the change back afterwards.
- **Break:** the change is not set aside; the second plan is refused too.
- **Not covered:** a change of the Talos or platform version that waits. The page says to stop and ask for help, on the same rule.

**6. The prompt is what applies.**

- **Given** the plan of 4,
- **when** the operator types `no`,
- **then** no VM, volume or etcd member has changed.
- **And when** they run sync again and type `yes`,
- **then** the plan it showed is applied, as in 1.
- **Break:** `yes` is typed where the stage expects nothing to change.

## Another host

Another host belongs to iteration 3a, with the dead host. Here the page stops that reader, as the replace page does with its swap of names, and no swap is left.

**7. A reader who needs another host is stopped before anything changes.**

- **Given** a lost control plane whose host can't run the replacement,
- **when** the operator follows the page's check,
- **then** the page tells them to change nothing, that the cluster keeps working on two control planes with none to spare, and to ask for help. The topology and etcd are as they were.
- **And** a reader who moved it to another host in the topology anyway is stopped at the plan by 4: the VM it creates is on another host.
- **How it is shown:** the text is read in review, since no command tells that a host can't run a VM. The script tests feed the rule of 4 a real plan with the VM's host changed, and one with a DNS line added.

## What must not change

**8.** `move` and `move3` pass as before. The entry page sends a reader with one lost control plane to this page, as today.

**9.** Every stop has a way on: another page, or "change nothing and ask for help". Read in review.

## Proof and cost

One stage, `lost3`, rewritten. The faults are made with `virsh`, `talosctl etcd forfeit-leadership` and `tofu taint`, none of which the page does.

- **One clean run:** about 75 minutes and 34 GiB, on three hosts. An estimate: three hosts and a cluster took 36 minutes, a replacement about 6, and the refusals apply nothing.
- **The breaks** are the larger cost: 10, each a run up to its judgement, 40 to 75 minutes. That is 7 to 12 hours of machine time, one at a time on a 62 GiB machine.
- **A cheaper way, to decide:** run live only the breaks of 1, 2, 3 and 6 (8 breaks, about 6 to 9 hours), and show those of 4 by feeding the rule changed copies of a real plan in the script tests.

## Choices left open

1. **The typed `yes`.** Recommended: the stage types it through a pseudo-terminal, which the command takes for a terminal (not tried). This goes beyond "a stage runs the plain command and then `--apply`" in [decisions.md](../decisions.md#a-command-that-asks-is-answered-on-the-page), decided because a stage could not answer a prompt.
2. **A waiting change (5).** Recommended: set it aside as written. The other way: stop and ask for help, which leaves a reader on two control planes.
3. **The breaks:** the cheaper way above is recommended.

## What a test can't show

- A disk that failed rather than was deleted.
- A large etcd: the runs held about 20 MB, so the new member caught up in seconds.
- That Talos keeps removing a member by hostname in a later version: each upgrade has to run the stage.

## Who wrote these

The author also builds them, which the way we work advises against. An outside read comes before the yes.
