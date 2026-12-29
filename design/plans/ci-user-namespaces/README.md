# The CI runners and BuildKit in a user namespace: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** the runners' pods and BuildKit run in a user namespace, by default from v0.3, and no adopter loses CI on the way without being told what to do.

**Tracked by:** [#1915](https://github.com/a-h-i/autark8s/issues/1915), which holds the outcome and what must keep holding. One iteration, one pull request.

| File                                                                                   | Holds                                                     |
| -------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| [design.md](design.md)                                                                 | The design, the update, the proof, and the open decisions |
| [iterations/1-user-namespaces-scenarios.md](iterations/1-user-namespaces-scenarios.md) | The scenarios                                             |
| [findings.md](findings.md)                                                             | What the design rests on, each fact with its source       |
