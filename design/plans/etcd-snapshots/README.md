# etcd snapshots: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** every cluster with a bucket has a recent etcd snapshot off its hosts, with nobody remembering to take one.

**Tracked by:** [#1029](https://github.com/a-h-i/autark8s/issues/1029).

| File                         | Holds                                                      |
| ---------------------------- | ---------------------------------------------------------- |
| [outline.md](outline.md)     | What is wanted and why                                     |
| [decisions.md](decisions.md) | What was decided, why, and what was rejected               |
| [findings.md](findings.md)   | What `talosctl`, `talos-backup` and Talos do, with sources |
