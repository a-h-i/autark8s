# Shipped apps use their cluster's certificate issuer

Shipped apps take their TLS certificates from the `ClusterIssuer` their cluster runs, without manual `issuerRef` patches, and `autark8s cluster sync` and `autark8s check` refuse any `Certificate` asking for a `ClusterIssuer` the cluster does not run.

Tracked in [#1785](https://github.com/a-h-i/autark8s/issues/1785); resolves [#1714](https://github.com/a-h-i/autark8s/issues/1714) and updates [#1707](https://github.com/a-h-i/autark8s/issues/1707).

| File                         | Holds                                                         |
| ---------------------------- | ------------------------------------------------------------- |
| [outline.md](outline.md)     | What is wanted and why, as agreed on 2026-12-28               |
| [design.md](design.md)       | Goals, architecture, costly choices, and the single iteration |
| [decisions.md](decisions.md) | Settled decisions and rejected alternatives                   |
| [findings.md](findings.md)   | Verified codebase facts and traps the plan rests on           |
