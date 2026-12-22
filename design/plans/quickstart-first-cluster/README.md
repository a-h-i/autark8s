# Quickstart to a synced cluster: plan

**Goal:** someone with one server follows the quickstart literally and ends with every Flux layer Ready.

**Tracked by:** [#1036](https://github.com/a-h-i/autark8s/issues/1036), with [#149](https://github.com/a-h-i/autark8s/issues/149), [#639](https://github.com/a-h-i/autark8s/issues/639), [#418](https://github.com/a-h-i/autark8s/issues/418).

**State:** the plan is approved (2026-12-22). Iterations 1 ([#1033](https://github.com/a-h-i/autark8s/pull/1033)) and 1b go in before the v0.2.0 tag. Iteration 1's scenarios wait for the maintainer's yes. The page was walked with one server and with two ([findings](findings.md)). The short page and the one for your own machine follow it, and the second was run against the published v0.2.0-rc.2.

| #   | Iteration                                       | Tracker                                              | Release | State       |
| --- | ----------------------------------------------- | ---------------------------------------------------- | ------- | ----------- |
| 1   | The v0.2 quickstart works as written            |                                                      | v0.2.0  | merged      |
| 1b  | `cluster add` pins the release by digest        | [#1034](https://github.com/a-h-i/autark8s/pull/1034) | v0.2.0  | merged      |
| 2   | `cluster add` writes a cluster that syncs       | #639, #418                                           | v0.2.x  | not started |
| 3   | The quickstart is run again before each release | #149                                                 | v0.2.x  | not started |

| File                         | Holds                                                 |
| ---------------------------- | ----------------------------------------------------- |
| [outline.md](outline.md)     | The problem, the outcome and what is out of scope     |
| [design.md](design.md)       | The iterations                                        |
| [decisions.md](decisions.md) | The decisions in force, and the alternatives rejected |
| [findings.md](findings.md)   | What was checked and what the walks showed            |
