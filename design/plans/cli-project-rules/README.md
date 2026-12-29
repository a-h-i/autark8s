# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1779](https://github.com/a-h-i/autark8s/issues/1779). Iteration 1 settles it for the names of clusters, hosts and vSwitches.

**Where it stands (2026-12-29):** the plan is approved and nothing is built. The scenarios of iteration 1 are written, reviewed independently and approved.

| File                                                               | Holds                                                                                      |
| ------------------------------------------------------------------ | ------------------------------------------------------------------------------------------ |
| [design.md](design.md)                                             | The two diagrams, the owners, when a command refuses, what it prints, the order, the calls |
| [findings.md](findings.md)                                         | Every place a name comes in, the rules with more than one owner, the settings readers left |
| [decisions.md](decisions.md)                                       | What the maintainer decided, and what was turned down                                      |
| [iterations/1-names-scenarios.md](iterations/1-names-scenarios.md) | The scenarios of iteration 1, its entry points to tick off, and the tests that change      |

## Open questions

Three, on iteration 7, a draft: [yaml-writes.md](yaml-writes.md) is its design, [yaml-writes-findings.md](yaml-writes-findings.md) what it rests on, and [questions.md](questions.md) what the maintainer still decides. For iterations 1 to 6 there are none. The maintainer answered six on 2026-12-28 ([decisions.md](decisions.md)). The lead settled three more, found by writing the scenarios of iteration 1, as calls 13 to 15 of [design.md](design.md#calls-made-without-the-maintainer).
