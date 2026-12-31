# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1834](https://github.com/a-h-i/autark8s/issues/1834).

**Where it stands (2026-12-30):** the plan is approved, iteration 7 included, and iterations 1 to 3 are built. Iterations 4 to 6 are built as part of iteration 7, which moves every command onto a facade: all but the test tools of [the ninth pull request](yaml-writes.md#3-the-order) is built, and `observability set` and `unset` are left. What iteration 3 built moved to [the project model](../../the-project-model.md#where-autark8syaml-names-a-cluster) and [the project settings](../../../docs/project/settings.md). What iteration 2 built moved to [the project model](../../the-project-model.md#files-the-commands-start). What iteration 1 built moved to [the project model](../../the-project-model.md#names-of-clusters-hosts-and-vswitches) (the rule and who asks it, identity, folder reads and lists, the order of `host remove`, a cluster under a refused name) and [the topology page](../../../docs/project/topology.md) (what a name may be).

| File                                               | Holds                                                                                      |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| [design.md](design.md)                             | The two diagrams, the owners, when a command refuses, what it prints, the order, the calls |
| [findings.md](findings.md)                         | What a plan reads, rules with two owners, settings readers left, faults not fixed          |
| [yaml-writes.md](yaml-writes.md)                   | Iteration 7: the YAML layer, the facade and the order                                      |
| [yaml-writes-findings.md](yaml-writes-findings.md) | The functions that move, by pull request                                                   |
| [decisions.md](decisions.md)                       | What the maintainer decided, and what was turned down                                      |

## Open questions

None. The maintainer answered six on 2026-12-28 ([decisions.md](decisions.md)), and one on 2026-12-29: `cluster add` refuses `autark8s` and the nine names YAML can misread ([the project model](../../the-project-model.md#names-of-clusters-hosts-and-vswitches)). The lead settled three more, found by writing the scenarios of iteration 1, as calls 13 to 15 of [design.md](design.md#calls-made-without-the-maintainer).
