# Real hardware for the tests: plan

A plan, not a description of the repo: nothing here is built yet.

**Goal:** a small, rebuildable lab of real servers on a provider with no native vSwitch, where a release candidate runs the path an adopter runs before it reaches adopters.

**Why:** CI and the dev platform test the machinery on VMs. They cannot show real firmware, real drives, a provider's rescue, a network the platform does not own, or the path with no vSwitch.

**Tracked in:** [#139](https://github.com/a-h-i/autark8s/issues/139). The €4.99 Atom floor probe is noted on [#141](https://github.com/a-h-i/autark8s/issues/141).

**State:** being designed. The first host is decided: one OVH Kimsufi KS-1.

| File                         | Holds                                              |
| ---------------------------- | -------------------------------------------------- |
| [design.md](design.md)       | The design as it stands, rewritten as it changes   |
| [decisions.md](decisions.md) | Each decision, dated, with its reason, append-only |
| [questions.md](questions.md) | What is still open, and who has to answer          |
| [findings.md](findings.md)   | Facts looked up for the plan, with their sources   |
