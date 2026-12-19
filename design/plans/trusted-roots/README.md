# Trusted roots: plan

**Goal:** a project names its private CA roots once, and its hosts, nodes and pods trust them.

**Tracked by:** [#456](https://github.com/a-h-i/autark8s/issues/456).

**State:** the plan is approved (2026-12-18). Iterations 1 to 3b are merged; iteration 3c is in review.

| #   | Iteration                                         | Tracker | Pull request                                       | State       |
| --- | ------------------------------------------------- | ------- | -------------------------------------------------- | ----------- |
| 1   | Nodes and the API server trust the roots          |         | [#691](https://github.com/a-h-i/autark8s/pull/691) | merged      |
| 2   | Hosts trust the roots                             |         | [#692](https://github.com/a-h-i/autark8s/pull/692) | merged      |
| 3   | Pods get a bundle, and logs reach a private store |         | [#731](https://github.com/a-h-i/autark8s/pull/731) | merged      |
| 3b  | Metrics and traces reach a private store          |         | [#770](https://github.com/a-h-i/autark8s/pull/770) | merged      |
| 3c  | Backups and snapshots reach a private store       |         | [#777](https://github.com/a-h-i/autark8s/pull/777) | in review   |
| 4   | Sign-in and routes behind a private root          |         |                                                    | not started |
| 5   | Flux and the registry behind a private root       |         |                                                    | not started |

| File                         | Holds                                                        |
| ---------------------------- | ------------------------------------------------------------ |
| [outline.md](outline.md)     | The problem, the outcome, the names and what is out of scope |
| [design.md](design.md)       | The design, and each iteration's scope and Done when         |
| [decisions.md](decisions.md) | The decisions in force, and the alternatives rejected        |

The facts were looked up for the dev platform and stay with it, in its [findings.md](../dev-platform/findings.md): "Which parts of autark8s need a private root", "Which callers add a root, and which replace their roots" and "A node's trusted roots reach the API server on Talos, tried".
