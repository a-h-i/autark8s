# etcd snapshots: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** every cluster with a bucket has a recent etcd snapshot off its hosts, with nobody remembering to take one, and one command restores it.

**Tracked by:** [#1029](https://github.com/a-h-i/autark8s/issues/1029).

**Iterations 1 to 3 are built:** the commands ([why they are as they are](../../control-plane-recovery.md#a-snapshot-is-checked-before-anything-is-wiped)) and the schedule with its alert ([how it works](../../etcd-snapshots.md)). **Open:** a restore in CI, a live test across the three, and iteration 4, the walk of the runbooks.

| File                         | Holds                                                                    |
| ---------------------------- | ------------------------------------------------------------------------ |
| [outline.md](outline.md)     | What is wanted and why                                                   |
| [design.md](design.md)       | The general plan: the parts, the iterations, what is still to be settled |
| [decisions.md](decisions.md) | What was decided, why, and what was rejected                             |
| [findings.md](findings.md)   | What a snapshot holds, and what a run on Talos in containers showed      |
