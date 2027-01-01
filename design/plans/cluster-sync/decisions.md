# Decisions

## The planner

### Every strategy runs, and a graph orders their plans

- **Decided (the maintainer, 2026-12-31):** each strategy builds its own plan, and the builder joins them into a dependency graph from the start.
- **Why:** one sync can need DNS, files and an upgrade together. A rollout that cordons, drains and upgrades each node has dozens of steps, which a plain list does not order well.
- **Rejected:** choosing one strategy for a sync, and a fixed list of four or five plans.

### Strategies are made of strategies, and the order is computed

- **Decided (the maintainer, 2027-01-01):** a strategy composes others and orders them, and the builder computes the graph and refuses cycles.
- **Why:** commands do different things for the same change today. What they share has to be a part that each can place in its own order.
- **Rejected:** that each strategy names the steps it waits for. The order is then spread over the parts, and none can be used without its neighbours.

### Middleware can branch, and only along what the plan declares

- **Decided (the maintainer, 2026-12-31):** middleware does more than let a step run or stop it. It reacts to live results.
- **Decided (the maintainer, 2027-01-01):** the branches are built in iteration 3 and do not wait for the Talos upgrade.
- **Why:** a drain that a PodDisruptionBudget blocks leaves the node cordoned with the new Talos set to start at any reboot ([findings](../cluster-versions/findings.md)). The plan needs a way on from there.
- **Rejected:** middleware that changes the plan while it runs. `--apply` would then do what nobody saw.

### Decorators around steps and gatherers, and nowhere else

- **Proposed (the line lead, 2026-12-31):** the middleware of a step is a decorator, and gatherers get the same for a time limit and `--verbose`.
- **Rejected:** decorating strategies, guards or plans. Behaviour would hide in a wrapper that a test of the pure function does not see.

### The dry run is a numbered list

- **Decided (the maintainer, 2026-12-31):** the steps in the order they run, each with what it waits for.
- **Rejected:** an ASCII graph. With hosts, DNS, machines and the bootstrap in it, most joins no longer fit the drawing.

### etcd is saved before what can cost it its state, and never restored by a sync

- **Decided (the maintainer, 2026-12-31):** a snapshot is a step before an upgrade and before a control plane leaves. One that fails holds what waits for it. A restore stays a command of its own.
- **Why:** a restore loses state, and only the operator can say which snapshot to go back to and which control planes are gone.

### Steps that do not depend on a failed one go on

- **Decided (the maintainer, 2026-12-31).** DNS and the files go ahead when an upgrade fails, and the machines are held.
- **Rejected:** stopping the whole sync, as it does today.

### Each DNS action is a sub-plan with its own order

- **Decided (the maintainer, 2026-12-31).** Making a zone, delegating it, granting it, and adding, changing and deleting a record are different sub-plans.
- **Why:** they need different things, and different things need them. The API's record needs the hosts' proxies, and an app zone needs only its parent.
- **Proposed (the line lead, 2026-12-31):** deletes come after the machines. Today all DNS comes before them.
- **Rejected:** one DNS step, and one for each zone.

### Warnings come from the strategy, not from the command

- **Decided (the maintainer, 2027-01-01):** warnings, information and errors are about the action, so they belong to the steps, and one view shows every plan. A step that changes something can carry them, and a step can have nothing else.
- **Why:** each command that writes a cluster's files prints its own choice of them today, so some leave out what a sync would warn about ([#1584](https://github.com/a-h-i/autark8s/issues/1584)).
- **Rejected:** warnings as a second kind of value beside the steps. Every consumer would then handle two.

### The Git keys of Flux are part of a sync of a running cluster

- **Decided (the maintainer, 2027-01-01):** a sync brings a changed deploy key or changed Git host keys to the cluster.
- **Rejected:** only `cluster bootstrap --only flux`, as today. After `repo set` a sync would show nothing to do while Flux uses the old keys.

### The hosts are part of the plan

- **Decided (the maintainer, 2026-12-31):** the API's record is worth nothing without the hosts' HAProxy, so a sync has to take the hosts into account.
- **Decided (the maintainer, 2026-12-31):** a sync always runs the full `host configure`, which does what the topology entails.
- **Decided (the maintainer, 2027-01-01):** no guard on the hosts before the step exists. It would only live until the step, no release would have it, and it would miss a host without libvirt, where OpenTofu's plan fails first.
- **Rejected:** a play with only the bridge, the firewall and the proxy. It is a second way to set up a host, which can drift from the first.

### A sync of one cluster may change another's proxy

- **Decided (the maintainer, 2026-12-31):** `host configure` runs from any sync that needs it. A change to another cluster's proxy means that proxy was out of date.
- **Rejected:** a guard that refuses it and names the other cluster.

### Nothing checks that the project's files stay the same during a sync

- **Decided (the maintainer, 2026-12-31):** the operator is told not to edit them, as with OpenTofu modules during a run ([how it is built](../../cluster-plans.md#the-files-of-a-sync)).
- **Decided (the maintainer, 2027-01-01):** it holds for encrypted files too.

### OpenTofu's plan waits for a host that is not set up

- **Decided (the maintainer, 2027-01-01):** the preview lists the VMs from the topology, and the plan is made after the hosts' step and applied without a second question. It stops where it deletes a volume that the list did not name.
- **Rejected:** comparing the whole plan with the list, and asking again.
- **Rejected:** a sync that asks for `host configure` first, which is a step of this one.

### Bootstrapping a cluster is part of a sync

- **Decided (the maintainer, 2026-12-31):** `cluster sync` has a sub-plan for the bootstrap.
- **Why:** with the hosts, the DNS and the machines in the plan, it is the last part of making a cluster outside it.
- **Proposed (the line lead, 2026-12-31):** `cluster bootstrap` stays as a command on the same steps.

### Commit and push are steps

- **Decided (the maintainer, 2026-12-31):** a sync commits and pushes as steps of the plan, shown in the preview.
- **Why:** Flux applies what is pushed, so a sync that stops at written files leaves the cluster half in line. The operator sees the push before the yes.
- **Proposed (the line lead, 2026-12-31):** the push comes after the machines. The commit has only the files the sync read or wrote for the cluster.
- **Rejected:** holding Flux until the operator has pushed, which takes a second sync.

### The core and the new dry run come before Talos

- **Decided (the maintainer, 2026-12-31):** iterations 1 to 3 come before the Talos command.
- **Why:** the branches of a Talos upgrade need a dry run that can show them.
- **Cost:** v0.3 waits for the Talos command, and so for these.

### A timeline of facts, and states where behaviour differs

- **Decided (the maintainer, 2026-12-31):** a run keeps its facts as a timeline of snapshots. A snapshot shares its unchanged parts with the one before it.
- **Decided (the maintainer, 2026-12-31):** `--trace` writes the timeline to a file, with the commands that ran, for debugging.
- **Proposed (the line lead, 2026-12-31):** the phases of a machine are a list with one function. A sketch of the Talos upgrade written both ways planned the same steps, and six phases needed only two kinds of step.
- **Reopen the state pattern** when machines, phases and kinds of step grow, such as with probing servers and running playbooks.
- **Rejected:** states of the store, which is data and behaves the same whatever it holds, and an object for each state of a step, which would share with the middleware the job of driving it.

## Gathering

### Standard channels and workers

- **Decided (the maintainer, 2026-12-31).** The reads are a short, known list.
- **Rejected:**
  - `errgroup`: it cancels the other reads at the first error, and a silent node is no failure.
  - A circuit breaker: sync asks each node once, so a time limit does its work. Reopen when sync becomes a controller that keeps running.

## Markers

### Annotations on the nodes, and no state of sync's own

- **Decided (the maintainer, 2026-12-31):** an annotation on a node records intent, which is who changes it and towards which version, and never progress. One package sets, reads and clears it. The first one is the target version of a Talos upgrade.
- **Why:** sync can read what a node runs, but not who cordoned it or why it runs another version than the file's.
- **Rejected:**
  - A marker for how far an upgrade got. The nodes' versions say it, and a marker can be out of date.
  - A node label set through Talos. It is part of the machine config, which OpenTofu manages, so sync would see its own marker as a change. [Our labels](../../labelling-convention.md) are also only for what something selects on.
