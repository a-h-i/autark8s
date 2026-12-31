# etcd snapshots: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** every cluster with a bucket has a recent etcd snapshot off its hosts, with nobody remembering to take one, and one command restores it.

**Tracked by:** [#1029](https://github.com/a-h-i/autark8s/issues/1029).

**Iteration 1, `take`, `decrypt` and `verify`, is built** ([why it is as it is](../../control-plane-recovery.md#a-snapshot-is-checked-before-anything-is-wiped)). 2 can start. 3 and 4 are on hold until the CLI's YAML layer and facade are complete ([#1834](https://github.com/a-h-i/autark8s/issues/1834)).

| File                         | Holds                                                                    |
| ---------------------------- | ------------------------------------------------------------------------ |
| [outline.md](outline.md)     | What is wanted and why                                                   |
| [design.md](design.md)       | The general plan: the parts, the iterations, what is still to be settled |
| [decisions.md](decisions.md) | What was decided, why, and what was rejected                             |
| [findings.md](findings.md)   | What `talosctl`, `talos-backup` and Talos do, with sources               |
