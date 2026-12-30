# A cluster on any machine: plan

A plan, not a description of the repo: nothing here is built yet.

**Goal:** a cluster runs on hypervisor hosts and bare-metal Talos machines, mixed as you like, at any provider or at home, with or without a provider's vSwitch.

**Tracked in:** [#1931](https://github.com/a-h-i/autark8s/issues/1931), the plan's issue. Its parts are [#134](https://github.com/a-h-i/autark8s/issues/134), [#1932](https://github.com/a-h-i/autark8s/issues/1932) and [#135](https://github.com/a-h-i/autark8s/issues/135). Where things stand is there.

**What this plan is:** the overall design, and the order that keeps its parts from working against each other. Each part has a page of its own with its iterations. An iteration gets its scenarios when it is next.

| File                                                   | Holds                                                                  |
| ------------------------------------------------------ | ---------------------------------------------------------------------- |
| [design.md](design.md)                                 | The design across all parts, its diagrams, and the order               |
| [parts/mesh.md](parts/mesh.md)                         | Part 1: the nodes reach each other without a vSwitch                   |
| [parts/public-addresses.md](parts/public-addresses.md) | Part 2: extra IPs that a provider sends to one machine reach a Service |
| [parts/bare-metal.md](parts/bare-metal.md)             | Part 3: a machine that runs Talos itself is a node                     |
| [decisions.md](decisions.md)                           | What was decided, why, and what was rejected                           |
| [questions.md](questions.md)                           | What is open, and who or what answers it                               |
| [findings.md](findings.md)                             | The facts the design rests on, each with its source                    |
