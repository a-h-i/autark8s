# A VM's config ISO is always the one its install needs: plan

**Goal:** a VM that a sync gives a new system disk installs the current config, and a sync that stopped before the ISO was uploaded can be run again.

**Tracked by:** [#1171](https://github.com/a-h-i/autark8s/issues/1171), which holds the problem and the spike.

| File                         | Holds                                                 |
| ---------------------------- | ----------------------------------------------------- |
| [design.md](design.md)       | The design, the upgrade and the iterations            |
| [decisions.md](decisions.md) | The alternatives turned down, and why                 |
| [questions.md](questions.md) | What the maintainer has to decide                     |
| [findings.md](findings.md)   | What was run for this plan, beyond the spike on #1171 |
