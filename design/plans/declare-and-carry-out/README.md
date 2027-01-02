# Declare, then carry out: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** a command either changes what a project states, or carries it out, and everything that carries it out uses the same strategies.

**Tracked by:** [#2419](https://github.com/a-h-i/autark8s/issues/2419).

| File                                                             | Holds                                        |
| ---------------------------------------------------------------- | -------------------------------------------- |
| [outline.md](outline.md)                                         | What is wanted and why, and the order        |
| [decisions.md](decisions.md)                                     | What was decided, why, and what was rejected |
| [Observability design](iterations/observability-design.md)       | What the six commands leave to a sync        |
| [Observability scenarios](iterations/observability-scenarios.md) | How an adopter sees the change               |

The strategies, and the plan they share, come from [the plan of `cluster sync`](../cluster-sync/README.md).
