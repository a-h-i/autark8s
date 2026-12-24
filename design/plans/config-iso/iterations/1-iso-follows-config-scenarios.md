Status: approved 2026-12-24

# The config ISO follows every config change

Iteration 1 of [the plan](../design.md#1-the-config-iso-follows-every-config-change).

## Scenarios

**A node that installs again comes up on the current config**

- **Given** a running node, and a sync that changed its config without restarting its VM
- **When** the node installs again, after a `talosctl reset` or on a new system disk
- **Then** it comes up on the changed config
- **Level:** live, since only a real VM reads the ISO and shows that it was not restarted

**A sync that failed while writing an ISO is run again**

- **Given** a sync that failed before a VM's new ISO was written
- **When** I run the same sync again
- **Then** the VM's ISO holds the current config, and until then it held the old one whole
- **Level:** container for the old ISO staying whole when the transfer is cut; live for the second sync

**An ISO deleted under a running VM is not hidden**

- **Given** a running VM whose ISO someone deleted on the host
- **When** I sync
- **Then** the sync fails and says that the VM must be restarted, and the first sync after the restart writes the ISO
- **Level:** unit for which VMs may be written; live for the message and the restart, since only a real VM holds a deleted ISO open

**The first sync after the upgrade makes every ISO current**

- **Given** a running VM made by the release before, and a config that has not changed since
- **When** I sync for the first time after the upgrade
- **Then** its ISO is written with the current config, and the VM is not restarted
- **Level:** live, since the VM has to be made by the old module first

**A host address the platform can't follow is refused at the plan**

- **Given** a host file whose `libvirt_uri` has an option the platform can't honour, such as `socket`
- **When** I sync
- **Then** the plan fails and names `libvirt_uri`, and nothing is sent to the host
- **Level:** the module's `tofu test`

## How they are shown

Each outcome fits in a line, so no separate acceptance test is written. The builder's tests and the live run state it, and review reads them against the scenarios. [The plan](../design.md#1-the-config-iso-follows-every-config-change) lists the cases of each test.

- **Container:** the real `sshd` and libvirt of the plan's test host, with no stub of `ssh` or `virsh`. It needs the test host of [#1263](https://github.com/a-h-i/autark8s/pull/1263).
- **`tofu test`** shows that the plan is refused, and can't read the message. Review reads that it names `libvirt_uri`.
- **Live:** one VM on the dev platform goes through the plan's six results. The upgrade is result 1, the node that installs again is 2 to 4, the failed sync is 5, and the deleted ISO is 6.
  - **The new system disk:** a host of the small project has one volume group. The disk moves between that pool and `images`.
  - **The failed write:** it has to fail in our step and not in the provider, which connects first. Filling `/dev/shm` on the host should do that. This is from reading the design and was not run.

## Not covered

- **What the builder's own tests hold:** each accepted form of `libvirt_uri`, a wrong host key, a stopped libvirt, other bytes read back, and an ISO that is too large. They are parts of the write, not outcomes of their own.
- **A sync that stopped at the VM's first start:** the ISO was written, so the next sync follows the first scenario's rule. It [was run](../findings.md#a-sync-that-stopped) for the plan, without Talos.
- **One ISO that can't be written holds back the nodes' changes:** the nodes wait for every VM today already.
- **A new cluster:** `tests/e2e/run cluster` runs, as the plan says, to show that the real `cluster sync` still makes one.
- **What the plan [does not promise](../design.md#what-the-plan-does-not-promise):** a crash during the copy, two syncs at once, and a volume changed by hand while a sync applies.
