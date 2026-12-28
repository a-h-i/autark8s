# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1779](https://github.com/a-h-i/autark8s/issues/1779). Iteration 1 settles it for the names of clusters, hosts and vSwitches.

**Where it stands (2026-12-28):** the owners, the names, the refusing rule and the order are decided. The pages answer one independent review, and wait for the maintainer's yes. Nothing is built. [#1699](https://github.com/a-h-i/autark8s/pull/1699) and [#1763](https://github.com/a-h-i/autark8s/pull/1763) have merged. Iteration 1 starts when [#1756](https://github.com/a-h-i/autark8s/pull/1756) and then [#1766](https://github.com/a-h-i/autark8s/pull/1766) have merged too.

| File                         | Holds                                                                                      |
| ---------------------------- | ------------------------------------------------------------------------------------------ |
| [design.md](design.md)       | The two diagrams, the owners, when a command refuses, what it prints, the order, the calls |
| [findings.md](findings.md)   | Every place a name comes in, the rules with more than one owner, the settings readers left |
| [decisions.md](decisions.md) | What the maintainer decided, and what was turned down                                      |

## Open questions

None. The maintainer answered all six on 2026-12-28, and the answers are in [decisions.md](decisions.md).
