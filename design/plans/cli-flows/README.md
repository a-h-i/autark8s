# One `autark8s` command: plan

**Goal:** an adopter acts on their project, hosts and clusters through `autark8s` alone, with commands shaped around what they do and in what order, not one command per script.

**Tracked by:** [#313](https://github.com/a-h-i/autark8s/issues/313), and [#429](https://github.com/a-h-i/autark8s/issues/429) for the repository on any Git host.

Iterations 1–7 have merged. The [Robot migration](design.md#7-hetzner-442) is complete. Host and project sync is a separate proposal. Work on [retiring the tools archive](migration.md) is underway.

Next, review the inventory change and finish retiring the Python watcher. Once both scripts are gone, move the dependency pins, verify Renovate coverage and test fresh installs and upgrades together.

| #   | Iteration                                     | Tracker                                              | Pull request                                                                                                                                               | State     |
| --- | --------------------------------------------- | ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | --------- |
| 1   | Conventions and the rename                    | [#436](https://github.com/a-h-i/autark8s/issues/436) | [#446](https://github.com/a-h-i/autark8s/pull/446)                                                                                                         | merged    |
| 2   | Host verbs                                    | [#437](https://github.com/a-h-i/autark8s/issues/437) | [#459](https://github.com/a-h-i/autark8s/pull/459)                                                                                                         | merged    |
| 3   | `cluster add`, all in one                     | [#438](https://github.com/a-h-i/autark8s/issues/438) | [#458](https://github.com/a-h-i/autark8s/pull/458)                                                                                                         | merged    |
| 4   | Cluster access and a first sync               | [#439](https://github.com/a-h-i/autark8s/issues/439) | [#530](https://github.com/a-h-i/autark8s/pull/530)                                                                                                         | merged    |
| 5   | The repository and bootstrap                  | [#440](https://github.com/a-h-i/autark8s/issues/440) | [#635](https://github.com/a-h-i/autark8s/pull/635)                                                                                                         | merged    |
| 6   | The rest of the tree                          | [#441](https://github.com/a-h-i/autark8s/issues/441) | [#675](https://github.com/a-h-i/autark8s/pull/675), [#679](https://github.com/a-h-i/autark8s/pull/679), [#681](https://github.com/a-h-i/autark8s/pull/681) | merged    |
| 6   | Retire the macOS RAM disk wrapper             | [#313](https://github.com/a-h-i/autark8s/issues/313) | [#862](https://github.com/a-h-i/autark8s/pull/862)                                                                                                         | merged    |
| 7a  | Host list and status                          | [#442](https://github.com/a-h-i/autark8s/issues/442) | [#867](https://github.com/a-h-i/autark8s/pull/867), [#946](https://github.com/a-h-i/autark8s/pull/946)                                                     | merged    |
| 7b  | Remove verify, add hosts and set Robot names  | [#442](https://github.com/a-h-i/autark8s/issues/442) | [#927](https://github.com/a-h-i/autark8s/pull/927), [#938](https://github.com/a-h-i/autark8s/pull/938)                                                     | merged    |
| 7c  | Admin SSH keys                                | [#442](https://github.com/a-h-i/autark8s/issues/442) | [#944](https://github.com/a-h-i/autark8s/pull/944)                                                                                                         | merged    |
| 7d  | Rescue and hardware reset                     | [#442](https://github.com/a-h-i/autark8s/issues/442) | [#945](https://github.com/a-h-i/autark8s/pull/945)                                                                                                         | merged    |
| 7e  | vSwitches and Robot script removal            | [#442](https://github.com/a-h-i/autark8s/issues/442) | [#954](https://github.com/a-h-i/autark8s/pull/954)                                                                                                         | merged    |
| 8   | Host and project sync                         | [#443](https://github.com/a-h-i/autark8s/issues/443) |                                                                                                                                                            | proposed  |
| 9   | Auction list, watch and offline config        | [#444](https://github.com/a-h-i/autark8s/issues/444) | [#952](https://github.com/a-h-i/autark8s/pull/952), [#967](https://github.com/a-h-i/autark8s/pull/967)                                                     | merged    |
| 9   | Retire the Python watcher                     | [#444](https://github.com/a-h-i/autark8s/issues/444) |                                                                                                                                                            | pending   |
| 9a  | Go inventory and shared topology validation   | [#444](https://github.com/a-h-i/autark8s/issues/444) | [#972](https://github.com/a-h-i/autark8s/pull/972)                                                                                                         | in review |
| 9   | Dependency pins, upgrades and archive removal | [#444](https://github.com/a-h-i/autark8s/issues/444) |                                                                                                                                                            | pending   |

| File                         | Holds                                                                   |
| ---------------------------- | ----------------------------------------------------------------------- |
| [auction.md](auction.md)     | Go auction commands, real feed capture and replay tests                 |
| [migration.md](migration.md) | Sequence for the remaining scripts, Renovate and the release transition |
| [outline.md](outline.md)     | The problem and the outcome                                             |
| [design.md](design.md)       | The design, and each iteration's scope and Done when                    |
| [decisions.md](decisions.md) | Decisions and rejected alternatives                                     |
| [iterations/](iterations/)   | Implementation plans and acceptance scenarios                           |
| [questions.md](questions.md) | What is still open                                                      |
