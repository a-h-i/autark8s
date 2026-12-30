# The last resort: start again with the control plane that is left

Status: approved by Ahmed, 2026-12-29, with the order of scenario 1 changed the same day: `cluster bootstrap` waits for every node of the topology, so the lost control planes are made again before it. On the same day he approved the draft pages, and that "can't start" is `Failed` or an etcd that restarts forever: Talos 1.15 showed the second for a broken file, and no run has shown `Failed`.

**Outcome:** an operator with one control plane left, whose etcd is empty or can't start, and no snapshot that works, gets a working cluster again from the project. The workers and their disks stay.

**It delivers:** steps on `docs/runbooks/control-plane-failure/recreate-a-cluster.md`: check, accept the loss, wipe etcd's data on that control plane, then go on at "Make the VMs again" of the page for recovering without a snapshot. No command is added, and no VM is destroyed. The page for recovering without a snapshot also gets a small note: with the optional OpenBao, apps wait until it is restored.

## Scenarios

**1. The cluster comes back from the project.**

- **Given** one control plane is left, its etcd has no data, there is no snapshot, and a worker has files on its disk,
- **when** the operator follows the page,
- **then** the lost control planes are made again, etcd is bootstrapped, the API answers, every node is `Ready` and every Flux layer is ready. What lived only in the cluster is gone, as the page said. The worker's files are still there, and a second sync changes nothing.
- **Also when** etcd can't start, after a snapshot it refused or with none.

**2. Whoever has another way is turned back, with nothing wiped.**

- **Given** more than one control plane runs, or etcd names a leader, says `no leader` or doesn't answer, or a lost control plane can still start, or a snapshot has not been tried,
- **when** the operator opens the page,
- **then** its first step sends them back to "a control plane has failed" before any command that wipes.

**3. The loss is accepted before the wipe.**

- **Given** an operator whose case fits,
- **when** they reach the wipe,
- **then** they go on only if the project's Talos secrets open, they have looked everywhere for a snapshot, and they accept losing for good what only etcd held: Secrets made in the cluster, issued certificates, and each volume's link to its data. When etcd can't start they first save etcd's file, since it may be the only copy. Ahmed allowed this case on 2026-12-29: otherwise the reader stays stuck.
- **They take this way once.** If the cluster doesn't come back, the page stops them with everything kept.

## Links

From three stops: `control-plane-failed.md` (it runs, no snapshot, etcd has no data or can't start), `restore-etcd-after-quorum-is-lost.md` (etcd fails after the restore) and `start-etcd-from-a-snapshot.md` (etcd refuses the snapshot).

## How each is shown

| Scenario | By                                                                                                                                          |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| 1        | One live run and one break, `rebuild --three --one-left empty` or `broken`: control planes lost, one left, its etcd wiped, no snapshot used |
| 2, 3     | Review and a reader's walk: they are a person's answers                                                                                     |

Both ran on 2026-12-29 on Talos 1.15: `--one-left empty` clean, and `--one-left broken --break sync`, which saved the file of an etcd that can't start, brought the cluster back and failed at the second sync.

No run shows: an etcd that says `Failed`, a second sync that changes nothing after a broken etcd, recovering from the saved file, a cluster's only control plane, TopoLVM volumes, or OpenBao coming back.

## Not covered

- The Talos secrets are lost: the workers must go too, and every volume with them.
- The API doesn't answer after an empty start: its etcd may be healthy, so starting again is no cure.
- A lone control plane that says `no leader` after a restart: its state can be saved, so it is scenario 5 of iteration 3b.
