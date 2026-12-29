# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1779](https://github.com/a-h-i/autark8s/issues/1779). Iteration 1 settled it for the names of clusters, hosts and vSwitches.

**Where it stands (2026-12-29):** the plan is approved, and iteration 1 and 7.1 are built. Iterations 2 to 6 and 7.2 to 7.14 are not. What iteration 1 built moved to [the project model](../../the-project-model.md#names-of-clusters-hosts-and-vswitches) (the rule and who asks it, identity, folder reads and lists, the order of `host remove`, a cluster under a refused name) and [the topology page](../../../docs/project/topology.md) (what a name may be).

| File                                                                     | Holds                                                                                      |
| ------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------ |
| [design.md](design.md)                                                   | The two diagrams, the owners, when a command refuses, what it prints, the order, the calls |
| [findings.md](findings.md)                                               | What a plan reads, the rules with more than one owner, the settings readers left           |
| [decisions.md](decisions.md)                                             | What the maintainer decided, and what was turned down                                      |
| [iterations/2-starters-scenarios.md](iterations/2-starters-scenarios.md) | The scenarios of iteration 2, approved, with its entry points                              |

## Open questions

None. Iteration 7 is approved, on 2026-12-29: [yaml-writes.md](yaml-writes.md) is its design, [yaml-writes-findings.md](yaml-writes-findings.md) what it rests on, and [questions.md](questions.md) what the maintainer decided about it on 2026-12-29. For the other iterations, the maintainer answered six on 2026-12-28 ([decisions.md](decisions.md)), and one on 2026-12-29: `cluster add` refuses `autark8s` and the nine names YAML can misread ([the scenarios of iteration 2](iterations/2-starters-scenarios.md#decided-by-the-maintainer)). The lead settled three more, found by writing the scenarios of iteration 1, as calls 13 to 15 of [design.md](design.md#calls-made-without-the-maintainer).
