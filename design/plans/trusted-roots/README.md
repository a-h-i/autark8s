# Trusted roots: plan

**Goal:** a project names its private CA roots once, and its hosts, nodes and pods trust them.

**Tracked by:** [#456](https://github.com/a-h-i/autark8s/issues/456).

**What works already** is in [design/trusted-roots.md](../../trusted-roots.md) and [the capability](../../../docs/capabilities/trusted-roots.md): hosts, nodes, the API server, and the apps that write to object storage. This plan holds the two iterations that are left.

| #   | Iteration                                   | State       |
| --- | ------------------------------------------- | ----------- |
| 4   | Sign-in and routes behind a private root    | not started |
| 5   | Flux and the registry behind a private root | not started |

| File                     | Holds                                             |
| ------------------------ | ------------------------------------------------- |
| [outline.md](outline.md) | The problem, the outcome and what is out of scope |
| [design.md](design.md)   | What the two iterations hold, and their proofs    |

The facts are in the research pages: [how each tool takes a private CA](../../research/private-ca-callers.md), [a private root on a Talos node](../../research/talos.md#a-private-root-on-a-node) and [how TLS clients treat a private root](../../research/trust-stores.md).
