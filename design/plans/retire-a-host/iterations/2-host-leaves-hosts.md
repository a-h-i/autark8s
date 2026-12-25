# Iteration 2: the host leaves `hosts`

Status: approved 2026-12-25

## Decided (Ahmed, 2026-12-25)

**The step is a page of its own,** `docs/procedures/take-a-host-out-of-a-cluster.md`. The reasons, the cost and what was rejected are [below](#the-page-a-short-procedure-of-its-own).

**`host configure` is part of the step.** Without it, the cluster's bridge and VLAN port stay on a host that is kept. For a host about to be wiped it adds nothing, and iteration 3 can say to skip it.

## Outcome

Once the last VM of a cluster has left a host, an operator takes that host out of the cluster's `hosts`. Afterwards a `cluster sync` plans nothing, nothing of the cluster is left on the host, and the host can be switched off without breaking a sync.

## The page: a short procedure of its own

**The page:** `docs/procedures/take-a-host-out-of-a-cluster.md`, with three steps:

1. Take `<host>` out of `hosts` in `topology/clusters/<cluster>.yaml`.
2. `autark8s cluster sync <cluster>`: it says that nothing changed. Commit and push.
3. `autark8s host configure <host>`: it removes the cluster's bridge from the host.

- **Why a page:** three pages lead to this step: [remove-a-worker.md](../../../../docs/procedures/remove-a-worker.md), [move-a-control-plane.md](../../../../docs/runbooks/move-a-control-plane.md) and iteration 3's. A step that two runbooks need is written once, in `procedures/` ([the writing guide](../../../../docs/contributing/runbook-writing-guide.md)).
- **Cost:** about 150 words, a row in the procedures' README and in the website's navigation. Two pages change: the last line and the "isn't covered yet" sentence of the move page, and the "Leaves" bullet of the worker page.
- **Rejected, only a changed last line:** about 50 words, but copied into two pages now and a third in iteration 3.
- **Rejected, a step of the retire page alone:** a host that leaves one cluster and stays for another isn't retired, and its operator has no reason to open that page.
- **What would change this:** iteration 3 turning out to be the only page that needs the step.

## The scenarios

**1. The host leaves, and the cluster doesn't notice.**

- **Given** a cluster whose last VM on a host is gone, and a sync that says nothing changed
- **When** the reader takes the host out of `hosts` and runs `cluster sync`
- **Then** it says again that nothing changed, without asking, and the topology file is the only file to commit.
- **Test: live.**

**2. Nothing of the cluster is left on the host.**

- **Given** that host, in no other cluster, out of `hosts`
- **When** the reader runs `host configure` for it and answers yes
- **Then** the cluster's bridge and its VLAN port are gone. No VM, volume or network of the cluster is there, and the host still answers.
- **Test: live** for the host. **Script** for the judgement, on recorded output: it fails on a bridge or a VLAN port that is left, and on a list that can't be read.
- **Not a scenario:** what another cluster on the host needs stays. The network role's tests cover it.

**3. The host can be switched off.**

- **Given** the host out of `hosts`
- **When** it is switched off, and the reader runs `cluster sync`
- **Then** it says that nothing changed. While the host was listed, the same sync would have failed.
- **Test: live.** This is what "keep the old host running" at the end of the move page waits for.

**4. Too early is refused, and nothing changes.**

- **Given** a VM of the cluster that is still on the host, because its removal was never applied
- **When** the reader takes the host out of `hosts` and runs `cluster sync`
- **Then** the sync fails before it asks, the VM runs on, and the page says what to do: put the host back, and remove the VM first.
- **Test: live,** as a dry run between the worker page's steps 5 and 6, undone before step 6. The page names the message, which is OpenTofu's.
- **The other way to be too early,** a VM still in the topology, has its test: `undeclared_host` in `tofu/modules/topology/tests/unit.tftest.hcl`.

**5. A reader whose host doesn't answer knows whether they can go on.**

- **Given** a host that is dead or can't be reached
- **When** the reader opens the page
- **Then** it tells two cases apart. With no VM of the cluster left in a sync that was applied, the host can leave, without step 3. With a VM still there, it is a stop: the page doesn't cover it.
- **Test: review.** Scenario 3 shows the sync without the host.

## The live run

**The `worker` stage goes on after its last step.** Its worker was alone on `small-host-3`, so that host is empty then. No new stage and no new server. Scenario 4 is one dry run earlier in the same stage.

- **Order:** 4, then the worker page to its end, then 1, 2 and 3.
- **Estimated:** 5 to 10 minutes more than the stage's 30, most of it `host configure`.
- **Can it run:** `autark8s-dev server stop` exists, the fixture's cluster is on a vSwitch, so the host has a bridge and a VLAN port to lose, and the stage already reads that host over SSH. The new steps themselves were not tried.

## What the code does

- **The sync plans nothing.** Resources are made only for hosts that have VMs (`tofu/modules/topology/main.tf:110-111`, `outputs.tf:77-88`). `hosts` itself feeds the providers, the checks of the list, and the count of MAC addresses on a vSwitch port (`ports.tf:13`).
- **The way-out network and the Talos ISO** went with the last VM: they belong to the host's module (`tofu/modules/cluster-host/main.tf:14-35`).
- **The bridge and the VLAN port stay** until the next `host configure`. Ansible makes them for each host in `hosts`, with or without a VM (`cli/internal/ansible/inventory.go`, `addCluster`), and removes what no cluster declares (`plugins/filter/network.py:128-159`, `network_plan`). So `configure` comes after the edit: before it, it changes nothing.
- **At Hetzner the server stays on the vSwitch** until the next `hetzner vswitch sync`, which connects exactly the hosts that the vSwitch's clusters list. That sync refuses a listed host whose server is cancelled (`cli/internal/hetzner/vswitch_sync.go:88-90`), so a host leaves `hosts` before it is cancelled. Both are for iteration 3.

## What was tried, on 2026-12-25

No host, VM or libvirt daemon was touched.

- **Too early, both ways:** the repo's topology module, with a stand-in for the libvirt provider, under the pinned OpenTofu.
  - VM still in the topology: `VMs on a host the cluster doesn't list in hosts: small-worker-1.`
  - VM and host taken out in one edit: `Provider instance not present`, with the advice to put it back.
  - VM taken out and applied, then the host: `No changes.`
- **No check catches it before the plan.** On a copy of `fixture-projects/small` with a VM on a host that is not in `hosts`, `topology-schema`, `host-capacity`, `cluster-files`, `kustomize` and `tofu-validate` all pass, and `cluster sync --files-only` says that the files match. The step therefore runs the sync before the commit. A check of its own isn't proposed: the plan refuses in time.
- **An unreachable host:** the pinned libvirt provider, with addresses where nothing listens. A listed host with no resource on it is still dialled, and fails the plan. Out of the list, it is not.

## What no run here shows

- **The step after a control plane's move.** The commands are the same, and the move's own `host configure` has taken the API proxy off by then.
- **A host that stays in another cluster,** live. Script tests cover it.
- **A real vSwitch:** the server's membership at Hetzner.
- **A host that died with VMs on it:** [#378](https://github.com/a-h-i/autark8s/issues/378).
