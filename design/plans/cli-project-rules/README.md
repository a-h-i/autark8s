# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1779](https://github.com/a-h-i/autark8s/issues/1779). Iteration 1 settles it for the names of clusters, hosts and vSwitches.

**Where it stands (2026-12-28):** the plan is approved and nothing is built. Iteration 1 waits only for [#1756](https://github.com/a-h-i/autark8s/pull/1756).

| File                         | Holds                                                                                      |
| ---------------------------- | ------------------------------------------------------------------------------------------ |
| [design.md](design.md)       | The two diagrams, the owners, when a command refuses, what it prints, the order, the calls |
| [findings.md](findings.md)   | Every place a name comes in, the rules with more than one owner, the settings readers left |
| [decisions.md](decisions.md) | What the maintainer decided, and what was turned down                                      |

## Open questions

None. The maintainer answered all six on 2026-12-28, and the answers are in [decisions.md](decisions.md).
