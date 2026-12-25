# Retiring a host: plan

A plan, not a description of the repo.

**Goal:** an operator takes a host out of every cluster and out of the project without a red plan, a lost volume or a false alert, following [retire-a-host.md](../../../docs/runbooks/retire-a-host.md).

**Progress:** [#1255](https://github.com/a-h-i/autark8s/issues/1255). Iteration 1 is built: [removing a worker](../../../docs/procedures/remove-a-worker.md), and [why in that order](../../storage/topolvm.md#6-when-a-worker-leaves).

| File                         | Holds                                                     |
| ---------------------------- | --------------------------------------------------------- |
| [outline.md](outline.md)     | What is wanted, why, how we will know, the limits         |
| [design.md](design.md)       | The iterations, what each proves, and what stays unproven |
| [decisions.md](decisions.md) | What was decided, why, and what was rejected              |
| [iterations/](iterations/)   | Each iteration's scenarios; iteration 2's are a draft     |
