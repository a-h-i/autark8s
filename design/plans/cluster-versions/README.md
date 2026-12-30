# Cluster versions: plan

A plan, not a description of the repo: what is built is described in [the design page](../../kubernetes-upgrades.md).

**Goal:** an adopter moves a running cluster to a newer Kubernetes version by changing its file and running one command. Talos upgrades follow.

**Tracked by:** [#1401](https://github.com/a-h-i/autark8s/issues/1401). The wider work is [#527](https://github.com/a-h-i/autark8s/issues/527).

| File                                                                                                         | Holds                                                     |
| ------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------- |
| [outline.md](outline.md)                                                                                     | What is wanted and why                                    |
| [design.md](design.md)                                                                                       | What is still to be built: the upgrade and the iterations |
| [decisions.md](decisions.md)                                                                                 | The decisions in force                                    |
| [findings.md](findings.md)                                                                                   | What the spikes and the source reads showed               |
| [iterations/12-sync-runs-the-upgrade-scenarios.md](iterations/12-sync-runs-the-upgrade-scenarios.md)         | The scenarios of iteration 12, a draft                    |
| [iterations/13-sync-rebuilds-a-lost-node-scenarios.md](iterations/13-sync-rebuilds-a-lost-node-scenarios.md) | The scenarios of iteration 13, an early draft             |
