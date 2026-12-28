# Remove `v0.1` DNS manifests

`v0.3.0` ships without `v0.1`'s DNS manifests or migration runbook, and `autark8s update` ends short of `v0.3.0` when any cluster still needs to move off `v0.1` DNS on `v0.2` ([#968](https://github.com/a-h-i/autark8s/issues/968)).

| File                         | Purpose                                                |
| ---------------------------- | ------------------------------------------------------ |
| [outline.md](outline.md)     | Agreed outcome, scope, and constraints for `v0.3.0`    |
| [design.md](design.md)       | Goals, architecture, choices, and the single iteration |
| [decisions.md](decisions.md) | Recorded decisions and rejected alternatives           |
| [findings.md](findings.md)   | Codebase facts the plan rests on                       |
