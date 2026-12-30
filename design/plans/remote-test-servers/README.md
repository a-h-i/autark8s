# Real hardware for the tests: plan

A plan, not a description of the repo: nothing here is built yet.

**Goal:** a small, rebuildable lab of real servers on a provider with no native vSwitch, where a release candidate runs the path an adopter runs before it reaches adopters.

**Why:** CI and the dev platform test the machinery on VMs. They cannot show real firmware, real drives, a provider's rescue, or a network the platform does not own: the MTU a real path allows, and how the overlay fails when it does.

**Tracked in:** [#139](https://github.com/a-h-i/autark8s/issues/139). The €4.99 Atom floor probe is noted on [#141](https://github.com/a-h-i/autark8s/issues/141).

**State:** being designed; no phase is started. The phases are [design.md](design.md) section 3:

| Phase | What it proves                                                                                   | State       |
| ----- | ------------------------------------------------------------------------------------------------ | ----------- |
| 1     | One box: the rescue install, the host playbook, a single-host cluster, an update and a reinstall | not started |
| 2     | Two boxes: the overlay on a real network                                                         | not started |
| 3     | Three boxes: etcd quorum, a lost host, a rolling upgrade                                         | not started |

The first host is one OVH Kimsufi KS-1. The overlay is built on the dev platform first, and its design is [a cluster on any machine](../any-machine/README.md).

| File                         | Holds                                            |
| ---------------------------- | ------------------------------------------------ |
| [design.md](design.md)       | The design as it stands, rewritten as it changes |
| [decisions.md](decisions.md) | The decisions in force, by topic                 |
| [questions.md](questions.md) | What is still open, and who has to answer        |
| [findings.md](findings.md)   | Facts looked up for the plan, with their sources |
