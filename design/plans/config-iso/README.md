# A VM's config ISO always holds the current config: plan

**Goal:** a VM installs the config the project states now, whatever makes it install: a new system disk, a `talosctl reset`, or a sync that finishes what an earlier one began.

**Tracked by:** [#1171](https://github.com/a-h-i/autark8s/issues/1171), which holds the problem and the first spike.

| File                                                                                         | Holds                                         |
| -------------------------------------------------------------------------------------------- | --------------------------------------------- |
| [design.md](design.md)                                                                       | The design, the upgrade and the one iteration |
| [decisions.md](decisions.md)                                                                 | The decisions, and what was rejected          |
| [findings.md](findings.md)                                                                   | What was run, and what was not                |
| [iterations/1-iso-follows-config-scenarios.md](iterations/1-iso-follows-config-scenarios.md) | The scenarios of iteration 1                  |
