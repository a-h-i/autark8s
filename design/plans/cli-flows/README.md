# One `autark8s` command: plan

**Goal:** an adopter acts on their project, hosts and clusters through `autark8s` alone, with commands shaped around what they do and in what order, not one command per script.

**Tracked by:** [#313](https://github.com/a-h-i/autark8s/issues/313), and [#429](https://github.com/a-h-i/autark8s/issues/429) for the repository on any Git host.

**State:** iterations 1 through 7d are built, [7e](iterations/7e-hetzner-vswitch-scenarios.md) is in review, 8 has not started, and [9a](iterations/9a-ansible-inventory-scenarios.md) is built and in review.

| #   | Iteration                       | Tracker                                              | Pull request                                                                                                                                               | State       |
| --- | ------------------------------- | ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| 1   | Conventions and the rename      | [#436](https://github.com/a-h-i/autark8s/issues/436) | [#446](https://github.com/a-h-i/autark8s/pull/446)                                                                                                         | built       |
| 2   | Host verbs                      | [#437](https://github.com/a-h-i/autark8s/issues/437) | [#459](https://github.com/a-h-i/autark8s/pull/459)                                                                                                         | built       |
| 3   | `cluster add`, all in one       | [#438](https://github.com/a-h-i/autark8s/issues/438) | [#458](https://github.com/a-h-i/autark8s/pull/458)                                                                                                         | built       |
| 4   | Cluster access and a first sync | [#439](https://github.com/a-h-i/autark8s/issues/439) | [#530](https://github.com/a-h-i/autark8s/pull/530)                                                                                                         | built       |
| 5   | The repository and bootstrap    | [#440](https://github.com/a-h-i/autark8s/issues/440) | [#635](https://github.com/a-h-i/autark8s/pull/635)                                                                                                         | built       |
| 6   | The rest of the tree            | [#441](https://github.com/a-h-i/autark8s/issues/441) | [#675](https://github.com/a-h-i/autark8s/pull/675), [#679](https://github.com/a-h-i/autark8s/pull/679), [#681](https://github.com/a-h-i/autark8s/pull/681) | built       |
| 7   | `hetzner`                       | [#442](https://github.com/a-h-i/autark8s/issues/442) | [#938](https://github.com/a-h-i/autark8s/pull/938)                                                                                                         | in progress |
| 8   | Host and project sync           | [#443](https://github.com/a-h-i/autark8s/issues/443) |                                                                                                                                                            | not started |
| 9a  | Go Ansible inventory            | [#444](https://github.com/a-h-i/autark8s/issues/444) | [#972](https://github.com/a-h-i/autark8s/pull/972)                                                                                                         | in review   |
| 9   | Remaining archive consumers     | [#444](https://github.com/a-h-i/autark8s/issues/444) |                                                                                                                                                            | not started |

| File                         | Holds                                                                         |
| ---------------------------- | ----------------------------------------------------------------------------- |
| [auction.md](auction.md)     | Go auction commands, real feed capture and replay tests                       |
| [migration.md](migration.md) | Draft sequence for the remaining scripts, Renovate and the release transition |
| [outline.md](outline.md)     | The problem and the outcome                                                   |
| [design.md](design.md)       | The design, and each iteration's scope and Done when                          |
| [decisions.md](decisions.md) | The alternatives rejected                                                     |
| [questions.md](questions.md) | What is still open                                                            |
