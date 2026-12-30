# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1779](https://github.com/a-h-i/autark8s/issues/1779). Iteration 1 settled it for the names of clusters, hosts and vSwitches.

**Where it stands (2026-12-29):** the plan is approved and iterations 1 to 3 are built. Iterations 4 to 6 are not. The [scenarios of the first part of iteration 4](iterations/4-checked-cluster-file-scenarios.md) are a draft, with a proposed cut of the iteration. What iteration 3 built moved to [the project model](../../the-project-model.md#where-autark8syaml-names-a-cluster) and [the project settings](../../../docs/project/settings.md). What iteration 2 built moved to [the project model](../../the-project-model.md#files-the-commands-start). What iteration 1 built moved to [the project model](../../the-project-model.md#names-of-clusters-hosts-and-vswitches) (the rule and who asks it, identity, folder reads and lists, the order of `host remove`, a cluster under a refused name) and [the topology page](../../../docs/project/topology.md) (what a name may be).

| File                                                                                             | Holds                                                                                      |
| ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------ |
| [design.md](design.md)                                                                           | The two diagrams, the owners, when a command refuses, what it prints, the order, the calls |
| [findings.md](findings.md)                                                                       | What a plan reads, rules with two owners, settings readers left, faults not fixed          |
| [decisions.md](decisions.md)                                                                     | What the maintainer decided, and what was turned down                                      |
| [iterations/4-checked-cluster-file-scenarios.md](iterations/4-checked-cluster-file-scenarios.md) | The cut of iteration 4, and the scenarios of its first part                                |

## Open questions

None. Iteration 7 is approved, on 2026-12-29: [yaml-writes.md](yaml-writes.md) is its design, [yaml-writes-findings.md](yaml-writes-findings.md) what it rests on, and [questions.md](questions.md) what the maintainer decided about it on 2026-12-29. For the other iterations, the maintainer answered six on 2026-12-28 ([decisions.md](decisions.md)), and one on 2026-12-29: `cluster add` refuses `autark8s` and the nine names YAML can misread ([the project model](../../the-project-model.md#names-of-clusters-hosts-and-vswitches)). The lead settled three more, found by writing the scenarios of iteration 1, as calls 13 to 15 of [design.md](design.md#calls-made-without-the-maintainer).
