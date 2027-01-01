# Quickstart to a synced cluster: plan

**Goal:** someone with one server follows the quickstart literally and ends with every Flux layer Ready.

**Tracked by:** [#1036](https://github.com/a-h-i/autark8s/issues/1036).

**What works already:** [the quickstart](../../../docs/quickstart.md), followed as written, ends in a synced cluster, with the worker added by hand. This plan holds what is left.

| #   | Iteration                                       | Tracker                                                | State                                                      |
| --- | ----------------------------------------------- | ------------------------------------------------------ | ---------------------------------------------------------- |
| 2   | `cluster add` writes a cluster that syncs       | [#418](https://github.com/a-h-i/autark8s/issues/418)   | the worker is left                                         |
| 3   | The quickstart is run again before each release | [#149](https://github.com/a-h-i/autark8s/issues/149)   | the stage is there, its place in the release steps is left |
|     | A warning when a server can't run VMs           | [#1042](https://github.com/a-h-i/autark8s/issues/1042) | not started                                                |

| File                         | Holds                                                 |
| ---------------------------- | ----------------------------------------------------- |
| [outline.md](outline.md)     | The problem, the outcome and what is out of scope     |
| [design.md](design.md)       | What is left to build                                 |
| [decisions.md](decisions.md) | The decisions in force, and the alternatives rejected |
| [findings.md](findings.md)   | What the walks showed that the open work rests on     |
