# Moving and recovering a control plane: plan

A plan, not a description of the repo. It began as the plan for moving a control plane and now also holds the recovery of one that failed.

**Goal:** an adopter moves a control plane, or recovers one that partly or fully failed, from the published pages, without a step that can destroy the cluster by a wrong answer.

**Where things stand:** the move and three recovery cases have a page and a test that runs it. A review of all of them found that no page is fully proven and none is fit for a reader in an outage: [tracking.md](tracking.md). A host that no longer answers has no page and no run.

**Next step:** the two pull requests in progress land (iteration 0), then the fixes that keep a reader from harm (iteration 1).

**Tracked in:** [#184](https://github.com/a-h-i/autark8s/issues/184), [#1028](https://github.com/a-h-i/autark8s/issues/1028), [#378](https://github.com/a-h-i/autark8s/issues/378).

| File                         | Holds                                                                  |
| ---------------------------- | ---------------------------------------------------------------------- |
| [outline.md](outline.md)     | The outcomes wanted, why, how we will know, the limits                 |
| [design.md](design.md)       | The deliverables, the pages' shape, the iterations and who builds them |
| [tracking.md](tracking.md)   | Each page's state, and every open item: to fix, to prove, to write     |
| [decisions.md](decisions.md) | What was decided, why, and what was rejected                           |
| [questions.md](questions.md) | What is open, and who answers it                                       |

The sections below are what the runs before 2026-12-23 showed. They move to `findings.md` when the pull requests that still edit them have merged.

## Recovery cases

Each case is proven by one run.

| Case                                                                                                  | Run                          |
| ----------------------------------------------------------------------------------------------------- | ---------------------------- |
| One control plane lost, with a snapshot (VM made again from the project)                              | run: `tests/e2e/run lost`    |
| One control plane lost, without a snapshot                                                            | run: `tests/e2e/run rebuild` |
| Three control planes, a rolling move                                                                  | run                          |
| Three control planes, a lost member replaced ([#1028](https://github.com/a-h-i/autark8s/issues/1028)) | run                          |
| Three control planes, quorum lost (two lost, then all three)                                          | by hand                      |

## Limits

- The dev platform only. No real cluster or host: a move on an adopter's cluster is theirs.
- The etcd snapshot holds the cluster's Secrets: a stage keeps it in the run's own folder and removes it with the run.
- No new `prevent_destroy`, and none removed.
- Stop, and decide again, if iteration 1 shows the runbook's path is wrong in substance, not in wording.

## Not in this plan

- **One command that performs the move, or a family of commands for disaster-recovery kinds of work** (move a control plane, replace a lost one, restore etcd from a snapshot). It becomes an issue when this plan closes, with what the iterations taught: which steps needed judgement, and what a command that can be resumed must remember across the point of no return.
- The rest of #184: retiring a host, the wipe, the provider's cancellation.
- A cluster with two control planes, or more than three.

## What iteration 1 showed

Run: `tests/e2e/run move`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-move-stage). The move needed no product change.

- **`talos_cluster` changes in place** when the control plane is added and when the old one leaves. No plan replaced it.
- **A sync between the reset and the topology edit starts the old VM again:** its plan changes `libvirt_domain` `running` from `false` to `true`. What the VM then does was not run.
- **The old control plane's system disk leaves through sync alone.** Before it asks, sync lists the disk and names the control plane.
- **For iteration 3:** a control plane that was reset and is still in the topology shows as a `libvirt_domain` plan with `running = false -> true`, for a node that `kubectl get nodes` no longer lists and etcd no longer has as a member. A control plane being added has no domain yet, so its plan is a create, not a start. Sync already reads the cluster for TopoLVM volumes.
- **`autark8s cluster kubeconfig` and `cluster talosconfig` wait for the reset control plane while it is in the topology,** and fail (`dial tcp <old ip>:50000: no route to host`): the runbook says to keep one shell from step 1.
- **The API proxy** can be seen from the workstation, through each host's address (`curl --resolve`) and `ssh`: both proxies answer after the join and after the reset, the old host's proxy stops and loses its config after the old control plane leaves, and the new host's has only the new control plane.
- **The two-server stage has room for a second control plane** at 5120 MiB with a 96 GiB drive on the second server; at 6144 MiB and 64 GiB `host-capacity` fails. The stage grew by about 21 minutes.

## What iteration 2 showed

Run: `tests/e2e/run move3`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-move3-stage). The move needed no product change.

- **The fixture** is the small one, made three in the run's copy (`tests/e2e/three.sh`): a new fixture would repeat its secrets and its cluster name for a topology no check reads. Four servers: 8, 16, 8 and 8 GiB, so 42 GiB of available memory, 48 GiB of disk and about 56 minutes. The stage refuses below the memory.
- **etcd kept three voting members answering** at every sample, from before the join to the end (388 samples). The join makes four, the reset three again.
- **A host and its first control plane join in one change.** The commit adds the host to `hosts` and the control plane to the pool; the host is installed and on the vSwitch before. The plan makes the host's network, Talos ISO, volumes, domain and Talos machine. The runbook's prerequisite that the new host runs a node is dropped.
- **The first apply of the join once failed** (`connection refused` to the new node's port 50000, while its VM booted): the second apply made the Talos machine. One run in three.
- **`kubectl` through the API name answered `Unauthorized` on 12 of 30 calls** after a control plane had been suspended for 45 seconds by a `--break`: its clock was six minutes behind the host's and rejected a client certificate issued a minute before. It cleared when Talos set the clock.
- **The break `replace`** of the `move` stage taints `talos_cluster`: the plan then says `is tainted, so it must be replaced`, which the stage's check used to miss (the plan says `is tainted, so it must be replaced`).

The lost member is run by `tests/e2e/run lost3`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-lost3-stage), and answered by [the replace runbook](../../../docs/runbooks/replace-a-control-plane-while-etcd-has-quorum.md):

- **No product change was needed.** With the member's VM and volumes destroyed the API kept answering and etcd listed three members, two answering.
- **A sync while the member is lost** plans 4 to add, 2 to change and 1 to destroy: the lost VM's domain, config volume and system volume again and its config ISO replaced. It plans no change to `talos_cluster` or to any Talos machine, and no bootstrap. The runbook says not to apply it, expecting only an unconfigured VM; a later run by hand replaced a lost member that way once, with no stage yet ([tracking.md](tracking.md), iteration 3b).
- **Replacing is the move's steps from a member that is already gone**, without the reset: the member leaves etcd by `remove-member`, then one commit takes the old control plane out and the new one in on the same host. The page says so and does not repeat the move's steps.
- **#1027 did not appear:** after the replacement the worker's Cilium listed the API's Service address with a backend at each of the three control planes.
- **Quorum lost** had no run then; it was run by hand since, with no stage: see [tracking.md](tracking.md).

## What the lost-control-plane run showed

Run: `tests/e2e/run lost`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-lost-stage). It needed no product change.

- **Sync makes the VM again and does not bootstrap etcd.** With the VM and its volumes gone, sync's refresh drops them from the state and its plan creates the domain, the system volume and the config ISO. `talos_cluster` is in the state, so no plan creates or replaces it, and after the apply etcd is `Preparing`. The state needed no help: the sync after the recovery changes nothing.
- **The Cilium fault of [#1027](https://github.com/a-h-i/autark8s/issues/1027) appears** after the recovery onto a new VM: Flux's controllers, cert-manager and others crash with `no route to host` until Cilium restarts, and some stay in their restart delay for a few minutes.
- **A volume claim made before the snapshot is bound again with its file.** The data is on the worker's disk and the claim's objects are in the snapshot.
- **A smaller control plane can stall the cluster.** On the second server a control plane of 5120 MiB in place of one of 6144 MiB came back in one run of two with its scheduler evicted by the kubelet, and the cluster did not recover. The cause is not isolated. The stage therefore recovers on the same host.
- **The other host was run once by hand.** The plan then moves the API name's record to the new host, and destroys the cluster's network and Talos ISO on the old host. `host configure <new-host>` comes first. The recovery went as on the same host.

The case without a snapshot is run by `tests/e2e/run rebuild`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-rebuild-stage).

- **Sync makes the VM again and leaves `talos_cluster` alone**, as with a snapshot. `talosctl bootstrap` then starts an empty etcd, and `cluster bootstrap` installs Cilium, the policies and Flux again.
- **The worker does not join the new control plane by itself.** Its kubelet does not make its Node object again, so for two minutes and more the cluster lists the control plane only, and `cluster bootstrap` waits five minutes for two nodes and then fails (seen by hand). Restarting the worker's kubelet registers it, with no reset: its disk, config and certificates are those of the old cluster, whose CAs the Talos secrets bundle keeps.
- **What was lost, read from the cluster:** the volume claim and its volume, a Secret made in the cluster, and a certificate cert-manager issued with its Secret. The claim's file is still on the worker's disk.
- **#1027 did not appear:** after the rebuild every pod was ready and stayed so for a minute, with no Cilium restart.

## Not known

- Whether `autark8s host configure <old-host> --apply` after a control plane came back on another host removes the old host's proxy; the other host was run by hand without it.
- Whether a lost host, one that no longer answers, lets sync plan: its refresh and its destroy of what ran on it need the host.
