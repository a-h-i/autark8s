# Shipped apps use their cluster's certificate issuer

Shipped apps take their TLS certificates from the `ClusterIssuer` their cluster runs, without manual `issuerRef` patches, and `autark8s check` refuses any `Certificate` asking for a `ClusterIssuer` the cluster does not run.

Tracked in [#1785](https://github.com/a-h-i/autark8s/issues/1785) and [#1846](https://github.com/a-h-i/autark8s/issues/1846); resolves [#1714](https://github.com/a-h-i/autark8s/issues/1714) and updates [#1707](https://github.com/a-h-i/autark8s/issues/1707).

| File                                                                                                           | Holds                                                                           |
| -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| [outline.md](outline.md)                                                                                       | What is wanted and why, narrowed with the maintainer on 2026-12-29              |
| [design.md](design.md)                                                                                         | Goals, architecture, costly choices, and the single iteration                   |
| [decisions.md](decisions.md)                                                                                   | Settled decisions, the 2026-12-29 scope reversal, and rejected alternatives     |
| [findings.md](findings.md)                                                                                     | Verified codebase facts, existing-test interactions, and builder edge-test list |
| [iterations/1-shipped-apps-cluster-issuer-scenarios.md](iterations/1-shipped-apps-cluster-issuer-scenarios.md) | Six acceptance scenarios and the live `dev-platform` Forgejo proof              |
