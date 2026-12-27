# Iteration 3a: a dead host

Status: draft

**Outcome:** a host that is gone for good, with a control plane on it, leaves the project, and its cluster is whole again on the hosts that are left or on a new one. Today the entry page ends at "ask for help", and every `cluster sync` fails while the host is listed.

**It delivers** one page, "a host is gone for good"; the entry page's route to it; and a stage, `deadhost`. The steps are those [run by hand](../findings.md#a-dead-host): forget the host in the state, take it out of `hosts` and give its VMs a live host, configure that host, sync. Then the page of the case takes over.

## Words

- **Dead:** the server is off and can't start again with its disks: cancelled, broken, or switched off at the provider for good.
- **Cut off:** it doesn't answer, but may still run or start by itself.
- **Forget:** `autark8s cluster tofu <cluster> -- state rm 'module.host["<dead>"]'`. It touches nothing on the host.

## Scenarios

**Read 1, 2 and 5 one by one.** There a wrong step splits the cluster or loses data.

**1. Only a dead host is forgotten.**

- **Given** a host that doesn't answer,
- **when** the operator opens the page,
- **then** they go on only once they know, from the provider and not from its silence, that it is off and can't start again with its disks.
- **Refusals:** a host that is only cut off, one that may start by itself, and "not sure". The page sends them to get it back.

**2. Forgetting shows what it forgets first.**

- **Given** a dead host,
- **when** the operator runs the preview,
- **then** they see the VMs and volumes that will be forgotten, all of them on the dead host, and nothing has changed. They go on only if they accept that every disk in the list is lost.
- **Refusal:** a list that names another host.

**3. One of three control planes died with its host, and a worker with it.**

- **Given** a cluster with three control planes that lost a host with one of them and the only worker,
- **when** the operator follows the page, and gives both a live host under their old names,
- **then** etcd has three voting members, every node is `Ready`, every Kustomization is `True`, an object from just before the loss is there, the API's name no longer points at the dead host, and a second sync changes nothing.
- **What is lost,** and the page says so first: what the worker's disks held.

**4. The only control plane died with its host, and there is a snapshot.**

- **Given** a cluster whose only control plane was on the dead host, and a snapshot,
- **when** the operator follows the page, and then the page for that recovery,
- **then** the control plane runs on another host with the snapshot's state, and the checks of 3 hold, with one etcd member.

**5. The dead host never comes back.**

- **Given** a cluster that was recovered without the host,
- **when** the operator finishes the page,
- **then** it has told them, before the first change and again at the end, not to start the server or unlock its disks: its old control plane has the same name and address, and sync would say `nothing changed` beside it. The host's files leave the project, and the server is wiped from a rescue system or its drives are destroyed.

## How each is shown

| Scenario | By                                                                                                                      |
| -------- | ----------------------------------------------------------------------------------------------------------------------- |
| 1        | review: no run can show what a person knows. The stage shows that a sync fails and names the host while it is listed    |
| 2, 3     | the stage on three control planes: it stops the server that runs a control plane and the worker, and uses a fourth host |
| 4        | the same stage with one control plane                                                                                   |
| 5        | review. That an old host splits the cluster was seen by hand, and is not run again                                      |
| all      | a walk by an agent with only the published pages, as in iteration 2, for 3                                              |

The stage stops a server for real, as `worker` does today. It takes about an hour for each of the two clusters, with up to 42 GiB of memory for the larger one.

## Not covered

- **No snapshot and a dead host.** The page says to ask for help. Its steps worked by hand, though not from its own dead host.
- **Two hosts dead of three:** that is [iteration 3b's scenario 6](3b-quorum-lost.md#one-control-plane-survives), which needs this page.
- **Two clusters on one dead host:** the page says to do its steps for each. Not run.
- **A guard in the CLI:** `cluster forget-host` stays in [#1158](https://github.com/a-h-i/autark8s/issues/1158).
- **A host that comes back after days,** while the cluster has to change meanwhile.
