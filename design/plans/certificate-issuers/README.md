# Certificate issuers in `autark8s.yaml`: plan

A plan, not a description of the repo.

**Goal:** a project declares its named ACME DNS-01 certificate issuers under `certificates.issuers` in `autark8s.yaml`, `autark8s cluster sync` renders each wired to the cluster's ADI-bridge solvers, and `autark8s update` migrates `dns.acme_email` into `certificates.issuers.letsencrypt-dns01`.

**Tracked by:** [#1338](https://github.com/a-h-i/autark8s/issues/1338) (blocks [#147](https://github.com/a-h-i/autark8s/issues/147)).

| File                                                                                                     | Holds                                                       |
| -------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| [outline.md](outline.md)                                                                                 | What is wanted, why, how we will know, and what is left out |
| [design.md](design.md)                                                                                   | The architecture, the two iterations, and how each is shown |
| [decisions.md](decisions.md)                                                                             | What was decided, why, and what was rejected                |
| [findings.md](findings.md)                                                                               | Verified facts from the code and dependencies               |
| [iterations/1-schema-reader-and-update-scenarios.md](iterations/1-schema-reader-and-update-scenarios.md) | The acceptance scenarios for Iteration 1                    |
| [iterations/2-render-clusterissuers-scenarios.md](iterations/2-render-clusterissuers-scenarios.md)       | The acceptance scenarios for Iteration 2                    |
