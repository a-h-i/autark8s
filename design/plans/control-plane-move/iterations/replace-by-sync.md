# Iteration: replace a lost control plane with a plain sync

Status: draft

## To decide (Ahmed)

1. **Stop unless the inputs are known to be the applied ones** ([5](#the-inputs)). Cost: left on two control planes with no spare, and asking for help, is every reader whose project has any commit or edit since their last apply, for another cluster or an update too, and every reader who noted no commit. Recommended.
2. **The stage types `yes`** through a guarded pseudo-terminal ([6](#the-prompt)), which amends "a stage cannot answer a prompt" in [decisions.md](../decisions.md#a-command-that-asks-is-answered-on-the-page). Cost: a reader of the prompt and plan to keep, which must abort when their text changes. Recommended.
3. **9 breaks run live,** the rest are script tests: about 100 minutes for a clean run, and apart from it 6 to 8 hours 15 minutes for the breaks. Recommended.

## Outcome

A cluster of three lost one control plane's VM and system disk. Its reader checks the case, runs `cluster sync`, reads the plan, types `yes`, and has three control planes again under the same names. Nothing is removed from etcd by hand and the topology is not edited.

**Why:** the published page has the reader remove the member by hand, delete the node and rename the control plane in the topology, to do what one sync did in four runs out of four. Those runs applied with `--apply` and had no change waiting.

## Words

- **The lost one:** the control plane whose VM, system disk and config ISO are gone from a host that answers.
- **The survivors:** the other two.
- **The page's check:** what the page has the reader run before the sync.
- **Stop:** the reader answers no or goes no further, changes nothing, keeps every disk, and is told what to do next.
- **Break:** what the stage does wrong on purpose, to show that a judgement can fail.

**Read one by one:** 2, 3, 4, 5, 6 and 10. In each, a wrong step loses data or splits the cluster.

## The replacement

**1. The lost one is replaced, whichever it is.**

- **Given** three control planes, and one lost: the first by name or the last, etcd's leader or not (four cases),
- **when** the operator follows the page and types `yes` at sync's prompt,
- **then**:
  - etcd has three voting members, each answers by itself, and all name the same leader;
  - the lost one's old member ID is gone, and a new member has its hostname and address;
  - every node is `Ready`, every Flux layer is ready, and every pod is ready for a minute with no container restarting;
  - an object made just before the loss is there, with the same identity;
  - the survivors' VMs and disks are the ones they were, and the lost one's are new, on the same host. The stage reads both from the hosts before the loss, not from the topology;
  - the API answers at each host, and from before the loss to the last check no write fails for longer than 30 seconds, the last write included;
  - a second sync changes nothing, and the proxies were not configured again.

**2. The check goes on only with a quorum it has seen.** Sync also runs without quorum and says nothing: the new VM only waits.

- **Given** one control plane lost and nothing else wrong,
- **when** the operator runs the page's check,
- **then** it says to go on, and each part is there to see: each survivor answers `etcd status` itself, both name the same leader, that leader is one of the two, and each lists the three expected voting members.
- **Stops:** a survivor gives no answer in the check's time; the two name different leaders, or none; the members are not the expected three; anything the reader can't tell. The page sends them to the entry page, and no sync is run.
- **In the stage:** the second survivor is paused. Its silence and the other's missing leader are judged separately, so that a timeout alone does not count as both. The disagreement and the unexpected members are script tests on recorded output.

**3. The check goes on only with a loss it has confirmed.**

- **Given** one of: the VM is gone and its system disk is left; the VM is there and its system disk is gone; the VM is shut off with its disk; the config ISO is left; the host does not answer,
- **when** the operator runs the page's check,
- **then** it names what is left or what it couldn't read, and the page stops them. A host that gives no answer is not a host without the VM.
- **In the stage:** the first three and the config ISO are made on the run's own cluster; what can't be undone becomes the start of one of the four replacements. The silent host is a script test on recorded output. So is a pair on the config ISO alone: left, the check stops; gone with the rest, it goes on.

**4. The plan is the six actions, or the reader answers no.**

- **Given** a passed check,
- **when** the operator reads sync's plan,
- **then** they answer yes only when 5 holds and the planned actions are exactly these, for the lost one `<dead>` on its own host:
  - `terraform_data.vms` updated in place;
  - `<dead>`'s `libvirt_domain.this` created;
  - `<dead>`'s `libvirt_volume.system_controlplane[0]` created;
  - `<dead>`'s `libvirt_volume.config_iso` created;
  - `<dead>`'s `terraform_data.config_iso` replaced;
  - `<dead>`'s `terraform_data.system_disk` updated in place.
- **No otherwise:** any change to an existing domain or volume, any action on `talos_cluster` or a Talos machine, a DNS change, a file change, another node or host.
- The last word of an address is what counts: `module.cluster.module.talos_cluster.terraform_data.vms` is not an action on `talos_cluster`. What OpenTofu lists as "has been deleted" or "has changed" above the plan is what it found, not an action.
- **In the stage:** the plan of the replacement is accepted, and real plans are refused, none applied: `talos_cluster` tainted, a survivor's VM tainted, a survivor's vCPUs changed. One line changed or removed, another host and a DNS line are script tests.

## The inputs

**5. The reader says yes only when they know the inputs are the applied ones.** The new VM's config is built from what is checked out (`tofu/modules/talos-vm/iso.tf`). Its rebuild is one of the six actions, so a plan of six does not show that the inputs are current.

- **Given** a lost control plane, and the page's check,
- **when** the operator is asked, before the sync: "Has anything in the project been merged or edited since your last successful sync of this cluster, or was anything uncommitted when you ran it?"
- **then** they go on only when the answer is no. **Yes, or not sure, is a stop,** even when the plan is exactly the six actions.
- **What no means,** all of it:
  - their own record names the commit of a `cluster sync` of this cluster that applied its changes and finished. A preview, a declined prompt or a failed apply does not count;
  - that apply ran from a clean tree at that commit. A clean tree today does not show that it was clean then;
  - `git rev-parse HEAD` prints that commit, and `git status --short` prints nothing.
- **The same stop** for a waiting config, Talos or platform change, another `HEAD`, a changed or new file, no record, and a record that does not show each point above. The page says to apply nothing, to check out nothing, that the cluster keeps working on two control planes with none to spare, and to ask for help. The project and the survivors stay as they were.
- **The same plan, paired:** with known inputs it permits yes; with waiting or uncertain ones it does not.
- **What the stage knows:** it commits the project and applies it itself, so it holds the commit of the last successful apply, and can change the project after it.
- **In the stage:** a commit that changes no setting is made after the recorded apply: the plan is the six actions, and the check still stops. A machine config change and a Talos version change are made too, their real plans read and not applied. A platform change, a missing record, and a record of a preview, a declined prompt or an apply from a changed tree are script tests.
- **Not taken:** trust the plan alone. Nothing shows that every waiting change puts a line in it. Check out the last applied commit, replace, and bring the change back: it needs the same record, and can lose local work.
- **A finding for [#1158](https://github.com/a-h-i/autark8s/issues/1158):** autark8s records nothing about the last successful apply, so the only evidence is the operator's own note. A sync that recorded the commit would let the page check it.

## The prompt

**6. What the reader types is what happens.**

- **Given** the plan of 4,
- **when** the operator types `no`,
- **then** VMs, volumes and etcd members are as they were after the loss.
- **And when** they run sync again and type `yes`,
- **then** the plan it showed is applied, as in 1.
- **In the stage:** the command runs in a pseudo-terminal. The stage waits for the exact prompt, judges the plan shown before it sends `yes`, and aborts on other output or a timeout. A wrong `yes` is typed only by the break, on the run's own cluster, with a valid plan.

## The join

**10. Wrong members after the sync stop the reader.** Talos removes the old member by hostname before it adds the new one. A later version may not.

- **Given** an applied plan,
- **when** the operator waits for the new member to become a voter, for no longer than the page's time,
- **then** they go on only with three voters, the old ID not among them. A stale, extra or unpromoted member stops them: keep the disks and the members as they are, ask for help, remove nothing by hostname, and don't run the recovery again.
- **In the stage:** a script test on recorded output refuses four rows that hold the old ID and a learner, and three rows that still hold the old ID. The real join is run at every Talos upgrade.

## Another host

Another host belongs to iteration 3a, with the dead host. Here the page stops that reader, and no swap of names is left.

**7. A reader who needs another host is stopped before anything changes.**

- **Given** a lost control plane whose host can't run the replacement,
- **when** the operator follows the page's check,
- **then** the page tells them to change nothing, that the cluster keeps working on two control planes, and to ask for help. The topology and etcd are as they were.
- **And** a reader who moved it in the topology anyway is stopped at the plan by 4.
- **How it is shown:** the text is read in review, since no command tells that a host can't run a VM. The plan's refusal is a script test.

## What must not change

**8.** `move` and `move3` pass as before. The entry page sends a reader with one lost control plane to this page, as today.

**9.** Every stop has a way on: another page, or "change nothing and ask for help". Read in review.

## Proof and cost

One stage, `lost3`, rewritten, on three hosts and 34 GiB. The faults are made with `virsh`, `talosctl etcd forfeit-leadership`, `tofu taint` and edits of the run's copy, none of which the page does.

**Live breaks:**

- **1:** the object is deleted before it is read again; the new control plane is paused before the members are asked; the worker's size is changed before the second sync.
- **2:** the second survivor is not paused.
- **3:** the whole VM and disks are removed where a part should be left: one for the disk left, one for the VM left, one for the VM shut off.
- **5:** the commit after the recorded apply is left out. The plan must still be the six actions and the answer yes, so that a refusal for another reason fails the break.
- **6:** `yes` is typed where `no` is meant.

**Script tests,** to be written, and each to be seen failing when it is built; none exists yet: the leader and member judgements of 2; the silent host and the config ISO of 3; the changed and missing plan lines, the host and the DNS of 4 and 7; the platform change and the records that do not count of 5; 10; and the two judgements no live break of 1 reaches, a write gap and a restarted pod. They check what a judgement decides on the text it is given, not what a live command prints.

**Time, estimated:** a clean run about 100 minutes (three hosts and a cluster took 36, each replacement about 10, the refusals about 20). Apart from it, each break runs up to its judgement, 40 to 55 minutes: 6 to 8 hours 15 minutes for the nine, one at a time on a 62 GiB machine.

## What a test can't show

- A disk that failed rather than was deleted.
- A large etcd: the runs held about 20 MB, so the new member caught up in seconds.
- That a later Talos keeps removing a member by hostname: each upgrade has to run the stage.

## Who wrote these

The author also builds them, which the way we work advises against. An outside read comes before the yes.
