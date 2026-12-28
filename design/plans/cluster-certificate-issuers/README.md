# Per-cluster certificate issuers in `topology/clusters/<cluster>.yaml`: plan

A plan, not a description of the repo.

**Goal:** each cluster opts into the certificate issuers it runs under `certificates.issuers` in `topology/clusters/<cluster>.yaml` — naming any issuer declared in `autark8s.yaml`'s `certificates.issuers` or the predefined `selfsigned` issuer — while `autark8s update` migrates existing projects automatically and `infra:cert-manager:selfsigned` retires from `cluster component add`.

**Tracked by:** [#1508](https://github.com/a-h-i/autark8s/issues/1508).

| File                                                                                                           | Holds                                                       |
| -------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| [outline.md](outline.md)                                                                                       | What is wanted, why, how we will know, and what is left out |
| [design.md](design.md)                                                                                         | The architecture, the single iteration, and how it is shown |
| [decisions.md](decisions.md)                                                                                   | What was decided, why, and what was rejected                |
| [findings.md](findings.md)                                                                                     | Verified facts from the code and update-journey constraints |
| [iterations/1-cluster-certificate-issuers-scenarios.md](iterations/1-cluster-certificate-issuers-scenarios.md) | Approved Iteration 1 acceptance scenarios                   |
