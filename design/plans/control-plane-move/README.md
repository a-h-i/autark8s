# Moving a control plane: plan

Status: approved 2026-12-21

A plan, not a description of the repo. What exists: a draft of the runbook, [docs/runbooks/move-a-control-plane.md](../../../docs/runbooks/move-a-control-plane.md), written from one real run on an earlier release and not run in its present form. The website leaves it out.

**Goal:** someone moves a control plane to another host from the published runbook, on a cluster with one control plane or with several, without a step that can destroy the cluster by a wrong answer to a prompt.

**How we will know:** the dev platform's tests perform the move on a cluster with one control plane and on one with three, pass, and fail when a step is broken on purpose.

**Tracked in:** [#184](https://github.com/a-h-i/autark8s/issues/184), which asks for the page a control plane's move links to.

**Release:** after v0.2.0. Iterations 1 and 2 change pages, tests and perhaps a fixture, and need no release. Iterations 3 and 4 go out as a v0.2 patch if nothing an adopter does today is refused or changed, else they wait for v0.3.0.

## Iterations

Each is one pull request, and gets its scenarios approved before it is built.

| #   | Outcome                                                                                  | State   |
| --- | ---------------------------------------------------------------------------------------- | ------- |
| 1   | The move runs on the dev platform on a cluster with one control plane; runbook published | built   |
| 2   | The move runs on a cluster with three control planes, and the runbook covers it          | built   |
| 3   | `cluster sync` refuses the two mistakes the runbook warns about                          | planned |
| 4   | The runbook's checks are one `autark8s cluster prove` command                            | planned |

### 1. One control plane, on the dev platform

- A new stage after `tests/e2e/run cluster`: the small cluster's control plane moves to the second host by the runbook's own commands.
- It judges: one etcd member, on the new host; every node Ready; every Flux layer Ready; the API name holds only the new host; a second sync changes nothing. Each judgement has a `--break`, as the other stages have.
- The runbook is corrected by what the run shows, loses its "Unverified" note and its line under `exclude:` in `web-docs/nav.yaml`.
- It answers the draft's three open points: what sync shows when the control plane is added and when the old one leaves; whether a sync after the reset starts the old VM again; whether the old control plane's system disk leaves through sync alone.

### 2. Three control planes

- The same stage on a cluster with three control planes, run on a machine with the memory for it. It needs a fixture with three control planes: a new one, or the small one with a setting, chosen when the iteration is planned.
- It judges what iteration 1 judges, and that etcd never had fewer than three voting members answering.
- The run also covers a new host that joins the cluster with the control plane as its first node. The runbook's prerequisite that the new host already runs a node is then dropped, or kept with the reason the run gives.
- The runbook says what differs, written from the run: etcd keeps quorum throughout, so the "one sitting" rule and the point of no return change.
- **How the page shows the two cases:** one page, with `<n>` for the number of control planes. The commands are the same for one and for three; only the counts and the hosts that each get a `host configure` differ, so a tab group would repeat every command and the guide says tabs are for alternatives to one step. No collapsed note is needed.

### 3. Guard rails in `cluster sync`

For any number of control planes.

- Sync refuses a plan that replaces `talos_cluster`, and says why: a create aimed at an empty control plane bootstraps a second etcd.
- Sync refuses to start a control plane's VM that was reset and is still in the topology, and names the topology edit that comes first. How sync can tell is not known: iterations 1 and 2 find out.
- The runbook's two "answer no" lines become what sync does.
- Each refusal is judged for the release rule above when it is built: a refusal of something that only ever destroys a cluster is a fix; anything else is breaking.

### 4. The checks become a command

For any number of control planes.

- One `autark8s cluster prove` command for the runbook's "Expected" blocks: etcd's members, no learner, the same raft index, each node's static hosts, the API answering through a named host.
- The runbook's check blocks shrink to that command.
- The command's name is settled before it is built: an adopter's scripts will carry it.

## Recovery cases

Each case is proven by one run.

| Case                                                                                                  | Run     |
| ----------------------------------------------------------------------------------------------------- | ------- |
| One control plane lost, with a snapshot (VM made again from the project)                              | planned |
| One control plane lost, without a snapshot                                                            | planned |
| Three control planes, a rolling move                                                                  | run     |
| Three control planes, a lost member replaced ([#1028](https://github.com/a-h-i/autark8s/issues/1028)) | run     |
| Three control planes, quorum lost                                                                     | planned |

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

The lost member is run by `tests/e2e/run lost3`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-lost3-stage), and answered by [the replace runbook](../../../docs/runbooks/replace-a-lost-control-plane.md):

- **No product change was needed.** With the member's VM and volumes destroyed the API kept answering and etcd listed three members, two answering.
- **A sync while the member is lost** plans 4 to add, 2 to change and 1 to destroy: the lost VM's domain, config volume and system volume again and its config ISO replaced. It plans no change to `talos_cluster` or to any Talos machine, and no bootstrap. Applying it would only start an unconfigured VM; the runbook says not to.
- **Replacing is the move's steps from a member that is already gone**, without the reset: the member leaves etcd by `remove-member`, then one commit takes the old control plane out and the new one in on the same host. The page says so and does not repeat the move's steps.
- **#1027 did not appear:** after the replacement the worker's Cilium listed the API's Service address with a backend at each of the three control planes.
- **Quorum lost** was not run.
