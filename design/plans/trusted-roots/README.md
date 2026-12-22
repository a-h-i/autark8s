# Trusted roots: plan

**Goal:** a project names its private CA roots once, and its hosts, nodes and pods trust them.

**Tracked by:** [#456](https://github.com/a-h-i/autark8s/issues/456).

**State:** the plan is approved (2026-12-18). Iterations 1 to 3c are merged.

| #   | Iteration                                         | Tracker | Pull request                                       | State       |
| --- | ------------------------------------------------- | ------- | -------------------------------------------------- | ----------- |
| 1   | Nodes and the API server trust the roots          |         | [#691](https://github.com/a-h-i/autark8s/pull/691) | merged      |
| 2   | Hosts trust the roots                             |         | [#692](https://github.com/a-h-i/autark8s/pull/692) | merged      |
| 3   | Pods get a bundle, and logs reach a private store |         | [#731](https://github.com/a-h-i/autark8s/pull/731) | merged      |
| 3b  | Metrics and traces reach a private store          |         | [#770](https://github.com/a-h-i/autark8s/pull/770) | merged      |
| 3c  | Backups and snapshots reach a private store       |         | [#777](https://github.com/a-h-i/autark8s/pull/777) | merged      |
| 4   | Sign-in and routes behind a private root          |         |                                                    | not started |
| 5   | Flux and the registry behind a private root       |         |                                                    | not started |

| File                         | Holds                                                        |
| ---------------------------- | ------------------------------------------------------------ |
| [outline.md](outline.md)     | The problem, the outcome, the names and what is out of scope |
| [design.md](design.md)       | The design, and each iteration's scope and Done when         |
| [decisions.md](decisions.md) | The decisions in force, and the alternatives rejected        |

The facts were looked up for the dev platform and are in the research pages: [how each tool takes a private CA](../../research/private-ca-callers.md), [a private root on a Talos node](../../research/talos.md#a-private-root-on-a-node) and [how TLS clients treat a private root](../../research/trust-stores.md).
