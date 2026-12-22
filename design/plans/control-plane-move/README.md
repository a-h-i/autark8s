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
| 2   | The move runs on a cluster with three control planes, and the runbook covers it          | planned |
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
- **How the page shows the two cases** is decided here, when the differences are known: a tab group for the steps that differ ([documentation-guide.md](../../../docs/contributing/documentation-guide.md), "tabs"), if a reader follows more easily than through one long page with sections that don't apply. A collapsed note, which the website build doesn't have yet, is a follow-up of its own if tabs don't fit.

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

Each case is proven by one run. All are planned.

| Case                                                                                                  | Run     |
| ----------------------------------------------------------------------------------------------------- | ------- |
| One control plane lost, with a snapshot (VM made again from the project)                              | planned |
| One control plane lost, without a snapshot                                                            | planned |
| Three control planes, a rolling move                                                                  | planned |
| Three control planes, a lost member replaced ([#1028](https://github.com/a-h-i/autark8s/issues/1028)) | planned |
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

## Not known

- Whether a host and a control plane can be added in one change, with the control plane as the host's first node.
- How many servers and how much memory the three-control-plane stage needs. The two-server stage needs 26 GiB.
