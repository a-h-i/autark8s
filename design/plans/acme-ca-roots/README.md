# ACME issuer CA roots in `autark8s.yaml`: plan

A plan, not a description of the repo.

**Goal:** an ACME DNS-01 issuer under `certificates.issuers` in `autark8s.yaml` can list private CA root PEM files in `acme.ca_roots`, which `autark8s cluster sync` validates and base64-inlines into `ClusterIssuer.spec.acme.caBundle`.

**Tracked by:** [#147](https://github.com/a-h-i/autark8s/issues/147) (part of [#136](https://github.com/a-h-i/autark8s/issues/136)).

| File                                                                               | Holds                                                       |
| ---------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| [outline.md](outline.md)                                                           | What is wanted, why, how we will know, and what is left out |
| [design.md](design.md)                                                             | The architecture, the single iteration, and how it is shown |
| [decisions.md](decisions.md)                                                       | What was decided, why, and what was rejected                |
| [findings.md](findings.md)                                                         | Verified facts from the code and pinned dependencies        |
| [iterations/1-acme-ca-roots-scenarios.md](iterations/1-acme-ca-roots-scenarios.md) | The approved scenarios of iteration 1                       |
