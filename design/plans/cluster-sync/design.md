# Design

Status: draft

## The parts

```mermaid
flowchart LR
  gather["Gather<br/>queries, at once"] --> facts[Facts]
  facts --> strategies["Strategies<br/>pure"]
  strategies --> builder["Builder<br/>graph, guards"]
  builder --> plan["SyncPlan<br/>immutable"]
  plan --> preview["Preview, one question"]
  preview --> executor["Executor<br/>middleware around each step"]
```

- **Gather** runs queries only, at once, with a limited number of workers over standard channels. Every answer is kept with its own error. A node that does not answer is a fact, since recovering a cluster runs through sync. A fault in the project's files stops sync before anything else is asked.
- **A strategy** is a pure function from the facts to a plan of its own type, or to nothing. All of them run: Kubernetes, DNS, files, machines, and later Talos.
- **The builder** joins their plans into one `SyncPlan`, a dependency graph that can't be changed afterwards. It refuses a cycle, and a plan that a guard refuses.
- **A guard** is a pure function that lets a step go on or refuses it with the way on. The version skew policy is one. The same guard judges the gathered facts before the question, and live ones before the step.
- **The executor** runs the steps one at a time, in a fixed order that follows the graph. A step has a `Preview`, a query such as `talosctl`'s dry run, and a `Run`, a command.
- **Middleware** is a chain around each step. It reads live state, then lets the step run, waits, tries again, stops it, or takes a branch.
- **`cluster upgrade` stays a command.** It runs the Kubernetes strategy alone, with the same gatherers (those it needs), builder and executor.

## Rules

- **Only what was shown is run.** A branch is declared in the plan and shown with it. Middleware never adds a step.
- **A command is not undone.** A cleanup, such as making a node schedulable again, is a step of its own. It also runs after Ctrl-C.
- **Every step can be run again.** A sync that stopped is carried on by a new one, which gathers again.
- **When a step fails, those that depend on it are held and the others go on.** Sync then exits 1, and names what is done, what is held and the way on.

## What waits for what

| Step       | Waits for  | Why                                                                                                                                          |
| ---------- | ---------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| Kubernetes | nothing    |                                                                                                                                              |
| Machines   | Kubernetes | A node made on the newer version can't join an older API server                                                                              |
| DNS        | nothing    | Its records come from the hosts' addresses in the topology. It is there [before `cluster bootstrap`](../../dns.md), which is another command |
| Files      | nothing    | They are written in the project, and Flux applies them once they are pushed                                                                  |

## What the operator sees

```text
ci: 4 changes

[Kubernetes v1.36.8 -> v1.37.4] --ok------> [Machines: make ci-worker-2]
  3 control planes, then 1 worker  |          DELETES volume data-1 of ci-worker-1
                                   +-failed-> stop, Machines held
[DNS: 2 records added]
[Files: 3 written]
```

- **Always named:** what deletes data or restarts a node. An OpenTofu change that sync does not know is printed as it is.
- **`--verbose`** adds OpenTofu's whole plan and `talosctl`'s dry run. Without it, the steps of each node are folded into one box.

## Markers on the nodes

An annotation on a node records intent: who is changing it, and towards which version. It never records progress, which the node's running versions show.

- **The target of an upgrade,** an annotation under `autark8s.org/`, comes with the Talos strategy. It explains a node that a blocked drain left on the old Talos with the new one set to start at the next reboot, and a cluster on two versions. A Kubernetes upgrade needs none.
- **`talosctl` marks its own cordon** with `talos.dev/client-cordoned` ([Talos 1.15](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/constants/constants.go#L1069)). While `talosctl` cordons, sync reads that one and adds none. A node cordoned without it is the operator's, and sync leaves its cordon alone.
- **Set before sync touches the node, and cleared when the node is done.**
- **A marker is a hint.** Sync compares it with what the node runs, which wins. It can't read one while the Kubernetes API is down, and one on a lost node says nothing about whether the node comes back.
- **One package has the constants,** and only it sets, reads and clears them.

## Tests

- Strategies, guards, the builder and the drawing take values and return values.
- Gatherers, `Preview`, `Run` and middleware are tested with fakes behind small interfaces.
- The tests that run the command stay, and hold today's behaviour while the core changes.

## The iterations

1. **The core:** facts, strategies, graph and executor, with today's behaviour and output, for `cluster sync` and `cluster upgrade`. When it is too large to review, gathering comes first and the graph second.
2. **The new dry run:** the graph and `--verbose`.
3. **Independent steps go on** after one fails.
4. **Talos as a strategy,** with the first branches: a drain that is blocked, and a node that does not come back. It brings the annotation with the target version. Its behaviour is designed in [the cluster versions plan](../cluster-versions/design.md).
5. **A cordon of our own, with its annotation,** only when `talosctl`'s is not enough.
