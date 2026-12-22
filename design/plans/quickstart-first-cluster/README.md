# Quickstart to a synced cluster: plan

**Goal:** someone with one server follows the quickstart literally and ends with every Flux layer Ready.

**Tracked by:** [#149](https://github.com/a-h-i/autark8s/issues/149), [#639](https://github.com/a-h-i/autark8s/issues/639), [#418](https://github.com/a-h-i/autark8s/issues/418).

**State:** the plan is approved (2026-12-22). Iterations 1 ([#1033](https://github.com/a-h-i/autark8s/pull/1033)) and 1b go in before the v0.2.0 tag. Next: iteration 1's live runs.

| #   | Iteration                                       | Tracker                                              | Release | State       |
| --- | ----------------------------------------------- | ---------------------------------------------------- | ------- | ----------- |
| 1   | The v0.2 quickstart works as written            |                                                      | v0.2.0  | in progress |
| 1b  | `cluster add` pins the release by digest        | [#1034](https://github.com/a-h-i/autark8s/pull/1034) | v0.2.0  | in review   |
| 2   | `cluster add` writes a cluster that syncs       | #639, #418                                           | v0.2.x  | not started |
| 3   | The quickstart is run again before each release | #149                                                 | v0.2.x  | not started |

| File                         | Holds                                                 |
| ---------------------------- | ----------------------------------------------------- |
| [outline.md](outline.md)     | The problem, the outcome and what is out of scope     |
| [design.md](design.md)       | The iterations                                        |
| [decisions.md](decisions.md) | The decisions in force, and the alternatives rejected |
| [findings.md](findings.md)   | What was checked on `main`, with how                  |
