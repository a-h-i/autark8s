# Retiring a host: plan

A plan, not a description of the repo.

**Goal:** an operator takes a host out of every cluster and out of the project without a red plan, a lost volume or a false alert, following [retire-a-host.md](../../../docs/runbooks/retire-a-host.md).

**Progress:** [#1255](https://github.com/a-h-i/autark8s/issues/1255). Built: [removing a worker](../../../docs/procedures/remove-a-worker.md), with [why in that order](../../storage/topolvm.md#6-when-a-worker-leaves), and [taking a host out of a cluster](../../../docs/procedures/take-a-host-out-of-a-cluster.md).

| File                         | Holds                                                     |
| ---------------------------- | --------------------------------------------------------- |
| [outline.md](outline.md)     | What is wanted, why, how we will know, the limits         |
| [design.md](design.md)       | The iterations, what each proves, and what stays unproven |
| [decisions.md](decisions.md) | What was decided, why, and what was rejected              |
| [iterations/](iterations/)   | The scenarios of iteration 3, the last one, approved      |
