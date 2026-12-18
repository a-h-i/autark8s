# Trusted roots: plan

A plan, not a description of the repo. Nothing is built.

**Goal:** a project names its private CA roots once, and its hosts, nodes and pods trust them.

**Tracked in:** [#456](https://github.com/a-h-i/autark8s/issues/456).

**State:** the outline and the decisions are agreed; the high-level plan waits for approval.

| #   | Iteration                                                   | Pull request | State   |
| --- | ----------------------------------------------------------- | ------------ | ------- |
| 1   | Nodes and the API server trust the roots                    |              | planned |
| 2   | Hosts trust the roots                                       |              | planned |
| 3   | Pods get a bundle, and state reaches a private object store |              | planned |
| 4   | Sign-in, routes and certificates behind a private root      |              | planned |
| 5   | Flux, the registry and the runners behind a private root    |              | planned |

| File                         | Holds                                                  |
| ---------------------------- | ------------------------------------------------------ |
| [outline.md](outline.md)     | what is wanted and why, as agreed                      |
| [design.md](design.md)       | the goals, the architecture and the iterations         |
| [decisions.md](decisions.md) | the decisions in force, with what was rejected and why |

The facts the plan rests on were looked up for the dev platform and stay with it: [findings.md](../dev-platform/findings.md), "Which parts of autark8s need a private root", "Which callers add a root, and which replace their roots" and "A node's trusted roots reach the API server on Talos, tried".
