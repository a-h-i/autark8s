# Iteration 3a: a dead host

Status: approved by Ahmed, 2026-12-27

**Outcome:** a host that is gone for good leaves the project with one command, and its clusters are whole again on the hosts that are left. Today every `cluster sync` fails while the host is listed, and the entry page ends at "ask for help".

**It delivers,** in two pull requests: the command `autark8s host remove`; then the page "a host is gone for good", the entry page's route to it, and a stage, `deadhost`, that runs the page.

## The command

```text
autark8s host remove <host> [--move <cluster>/<vm>=<host>]... [--destroy <cluster>/<vm>]... [--apply]
```

- **It takes the host out of the project:** out of `hosts` in every cluster file, its VMs moved or dropped there, its VMs and disks out of each cluster's OpenTofu state, and its own files (`topology/hosts/<host>.yaml` and its encrypted variables) deleted. It touches nothing on the server.
- **It builds nothing.** `cluster sync` does that afterwards, and shows its plan as always.
- **The counterpart of `host add`,** also for a retired host, which has no VMs left.

## Words

- **Dead:** the server is off and can't start again with its disks: cancelled, broken, or switched off at the provider for good.
- **Cut off:** it doesn't answer, but may still run or start by itself.

## Scenarios

**Read 2, 3 and 8 one by one.** There a mistake splits a cluster or loses data.

**1. Every VM of the host gets a decision.**

- **Given** a dead host with VMs of one or more clusters,
- **when** the operator runs `host remove`,
- **then** it asks for each VM not named by `--move` or `--destroy`: which host it moves to, or that it is dropped. A VM's name includes its cluster, since two clusters can use one name.
- **Without a terminal,** it lists the VMs still without a decision and changes nothing.

**2. It shows what will happen and asks, before anything changes.**

- **Given** a decision for every VM,
- **when** the command has its answers,
- **then** it shows where each VM goes, which are dropped, and every disk that is lost, and asks whether the server is off for good, saying what happens if it starts again. On a no, or without a terminal and without `--apply`, no file and no state has changed.

**3. It refuses, and changes nothing, when:**

- the host still answers and has VMs: they are moved off first, by the pages for that;
- a VM would go to a host that isn't in the project, to the host being removed, to one without room for it, or to one that has a VM of the same name ([#1606](https://github.com/a-h-i/autark8s/issues/1606)).

**It doesn't refuse to drop a cluster's last control plane:** that one is gone either way, and a refusal would hold up the other clusters of the host. It says that this cluster can't be synced until its file has a control plane again.

**4. An interrupted run can be run again.**

- **Given** a run that stopped halfway,
- **when** the operator runs the same command again,
- **then** it finishes the removal, and `cluster sync` plans only what was chosen.

**5. One of three control planes died with its host, and a worker with it.**

- **Given** a cluster with three control planes that lost a host with one of them and a worker,
- **when** the operator follows the page and moves the two VMs to different hosts,
- **then** etcd has three voting members, every node is `Ready`, every Kustomization is `True`, an object from just before the loss is there, the API's name no longer points at the dead host, and a second sync changes nothing.

**6. The only control plane died with its host, there is a snapshot, and there is no room for the worker.**

- **Given** a cluster with one control plane and two workers, and a snapshot, that lost the host with the control plane and one worker,
- **when** the operator follows the page, moves the control plane and drops that worker,
- **then** the control plane runs on another host with the snapshot's state, the dropped worker is in neither the topology nor the cluster, and the checks of 5 hold, with one etcd member.

**7. The only control plane died with its host, and there is no snapshot.**

- **Given** a cluster whose only control plane was on the dead host, with a worker on a live one, and no snapshot,
- **when** the operator follows the page and moves the control plane, and then the page for a recovery without a snapshot,
- **then** the cluster runs again from what is in Git, the page has said first that what lived only in the cluster is lost, a file on the live worker's disk is still there, and the checks of 5 hold, with one etcd member.

**8. The dead host never comes back.**

- **Given** a cluster that was recovered without the host,
- **when** the operator finishes the page,
- **then** it has told them, before the command and again at the end, not to start the server or unlock its disks: its old control plane has the same name and address, and sync would say `nothing changed` beside it. The server is wiped from a rescue system, or its drives are destroyed.

**9. Tab completes the names.**

- **Given** a shell with completion set up,
- **when** the operator presses Tab in `host remove`,
- **then** it offers the project's hosts, and after `--move` and `--destroy` the VMs on the host already typed, and after a VM's `=` the other hosts. The hosts' names come from [the shell completion plan](../../shell-completion/README.md); the VMs' are read from the cluster files at each Tab, with no cache.

## How each is shown

| Scenario | By                                                                                           |
| -------- | -------------------------------------------------------------------------------------------- |
| 1 to 4   | the command's tests, with real topology files and a real OpenTofu state of a small test root |
| 5 to 7   | the stage: it stops the server for real. Three clusters, about an hour each                  |
| 8        | review. That an old host splits the cluster was seen by hand, and is not run again           |
| 9        | the command's tests                                                                          |
| the page | a walk of 5 by an agent with only the published pages                                        |

## Not covered

- **Telling a dead host from one that is cut off.** The command can't know. It refuses a host that answers, and otherwise asks.
- **A run that drops a control plane.** The command allows it. For one of three, the page says that etcd's member is removed by hand and that two control planes are worse than one. No stage runs it.
- **Two hosts dead of three:** [iteration 3b's scenario 6](3b-quorum-lost.md#one-control-plane-survives), which needs this command.
- **The server's vSwitch and contract at the provider:** as in the retire page.
- **A host that comes back after days,** while the cluster has to change meanwhile.
