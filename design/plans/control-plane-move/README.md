# Moving and recovering a control plane: plan

A plan, not a description of the repo. It began as the plan for moving a control plane and now also holds the recovery of one that failed.

**Goal:** an adopter moves a control plane, or recovers one that partly or fully failed, from the published pages, without a step that can destroy the cluster by a wrong answer.

**Where things stand (2026-12-28):** the entry page, the move, one of three lost, stopped control planes, the three recoveries of a cluster's only control plane, one control plane that outlives the others, every control plane lost in a cluster that had several, a host that is gone for good, quorum or every control plane lost with such a host, and one control plane left with no state and no snapshot are published, and each but the entry page has a stage. Still without steps: a control plane that is left alone and has restarted. [tracking.md](tracking.md) has every open item.

**Next step:** the walks left of iteration 2 and iteration 4. Of [iteration 3b](iterations/3b-quorum-lost.md#pull-requests) only the deferred 5 and 12's retry are left.

**Tracked in:** [#1160](https://github.com/a-h-i/autark8s/issues/1160), the plan's issue. It resolves [#1028](https://github.com/a-h-i/autark8s/issues/1028), [#995](https://github.com/a-h-i/autark8s/issues/995) and [#956](https://github.com/a-h-i/autark8s/issues/956), and gives [#378](https://github.com/a-h-i/autark8s/issues/378) its page.

| File                                                         | Holds                                                               |
| ------------------------------------------------------------ | ------------------------------------------------------------------- |
| [outline.md](outline.md)                                     | The outcomes wanted, why, how we will know, the limits              |
| [design.md](design.md)                                       | What is still to be built, the pages' shape, the iterations         |
| [tracking.md](tracking.md)                                   | Each page's state, and every open item                              |
| [findings.md](findings.md)                                   | What the runs showed                                                |
| [decisions.md](decisions.md)                                 | What was decided, why, and what was rejected                        |
| [questions.md](questions.md)                                 | What is open, and who answers it                                    |
| [iterations/3a-dead-host.md](iterations/3a-dead-host.md)     | The scenarios of iteration 3a, approved                             |
| [iterations/3b-quorum-lost.md](iterations/3b-quorum-lost.md) | The approved scenarios of iteration 3b, and which of them are built |
| [iterations/5-last-resort.md](iterations/5-last-resort.md)   | The scenarios of the last resort, approved                          |
