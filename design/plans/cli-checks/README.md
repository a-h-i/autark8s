# The CLI's checks: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** `autark8s check` and the commands refuse a topology fault before OpenTofu does, and a check that could not look says so instead of passing or hanging.

**Tracked by:** [#2264](https://github.com/a-h-i/autark8s/issues/2264).

| File                                                                                 | Holds                                              |
| ------------------------------------------------------------------------------------ | -------------------------------------------------- |
| [design.md](design.md)                                                               | The parts, the downloads and the three iterations  |
| [decisions.md](decisions.md)                                                         | What was decided, and what was left out            |
| [findings.md](findings.md)                                                           | What was run and measured, which the plan rests on |
| [iterations/1-topology-rules-scenarios.md](iterations/1-topology-rules-scenarios.md) | The scenarios of iteration 1                       |
| [iterations/2-runner-scenarios.md](iterations/2-runner-scenarios.md)                 | The scenarios of iteration 2                       |
