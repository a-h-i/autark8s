# Design

Status: draft

## The system

```mermaid
flowchart TB
  subgraph commands["Commands: output and one question"]
    sync["cluster sync"]
    upgrade["cluster upgrade<br/>Kubernetes only"]
  end
  subgraph pure["Pure: values in, values out"]
    facts[Facts] --> strategies["Strategies<br/>Kubernetes, DNS, files, machines, Talos"]
    strategies --> builder["Builder<br/>graph and guards"]
    builder --> plan["SyncPlan<br/>immutable"]
  end
  subgraph outside["Reaches the outside"]
    gatherers["Gatherers<br/>queries, at once"]
    executor["Executor<br/>steps, each in its middleware"]
  end
  sync --> gatherers
  upgrade --> gatherers
  gatherers --> facts
  plan --> executor
  gatherers -.-> world
  executor -.-> world
  world["The project's files, DNS drivers, OpenTofu,<br/>talosctl, kubectl"]
```

| Package                    | Holds                                                                       | Imports                                                    |
| -------------------------- | --------------------------------------------------------------------------- | ---------------------------------------------------------- |
| `cli/internal/syncplan`    | The graph, the builder, the executor, middleware, and the drawing of a plan | None of the packages below                                 |
| `cli/internal/clustersync` | `Facts`, the gatherers, the strategies and their guards                     | `syncplan`, `model`, `dns`, `entail`, `tofu` and `upgrade` |
| `cli/autark8s/cmd/cluster` | The flags, the question and the exit code                                   | both                                                       |

`dns`, `entail`, `tofu` and `upgrade` keep what they do. They import neither of the new packages.

## The parts

- **Gather** runs queries only, at once, with a limited number of workers over standard channels. Every answer is kept with its own error. A node that does not answer is a fact, since recovering a cluster runs through sync. A fault in the project's files stops sync before anything else is asked.
- **A strategy** is a pure function from the facts to a plan of its own type, or to nothing. All of them run: Kubernetes, DNS, files, machines, and later Talos.
- **The builder** joins their plans into one `SyncPlan`, a dependency graph that can't be changed afterwards. It refuses a cycle, and a plan that a guard refuses.
- **A guard** is a pure function that lets a step go on or refuses it with the way on. The version skew policy is one. The same guard judges the gathered facts before the question, and live ones before the step.
- **The executor** runs the steps one at a time, in a fixed order that follows the graph.
- **Middleware** is a chain of decorators around each step. It reads live state, then lets the step run, waits, tries again, stops it, or takes a branch.
- **Gatherers are decorated too:** a time limit, and the lines of `--verbose`, wrap any gatherer and are written once.
- **Strategies, guards and plans are not decorated.** They are pure, and what a wrapper would add to one belongs in it or in a guard, where it is seen.
- **`cluster upgrade` stays a command.** It runs the Kubernetes strategy alone, with the same gatherers (those it needs), builder and executor.

## A step

A step has one command and the queries around it:

| Part      | Kind    | When                    | For a Kubernetes upgrade                              |
| --------- | ------- | ----------------------- | ----------------------------------------------------- |
| `Preview` | query   | before the question     | `talosctl`'s dry run                                  |
| `Observe` | query   | just before the command | the nodes' versions and etcd's health, for the guards |
| `Run`     | command | after the guards        | `talosctl upgrade-k8s`                                |
| `Verify`  | query   | after the command       | every node is `Ready` on the file's version           |

- **The step brings its queries, and middleware calls them.** So middleware knows no nodes and serves every kind of step.
- **A query changes nothing in the project, the cluster or at a provider.** The one exception is `talosctl`'s dry run, which pulls the images to the nodes.
- **A command returns only whether it failed.** What it did is read by `Verify`, or by the next sync.

### The states of a step

```mermaid
stateDiagram-v2
  [*] --> Waiting
  Waiting --> Running: needs met
  Waiting --> Held: a need failed, or a guard refused
  Waiting --> Skipped: its branch was not taken
  Running --> Done: verified
  Running --> Failed
  Running --> Unknown: interrupted or timed out
  Unknown --> Done: verified
  Unknown --> Failed: verified
```

- **They are the same for every kind of step,** so one pure function gives the next state, and the executor drives it.
- **`Unknown` is its own state,** since a cluster can finish what was interrupted. Only `Verify` settles it. A step it can't settle stays `Unknown` in the report.
- **The sync has no state of its own.** Its result follows from its steps.

## The timeline of facts

`Facts` are a snapshot that never changes. A run keeps its snapshots in order: the first is what the plan was built from, and each `Observe` and `Verify` adds one, with its time and its step.

- **A guard can compare two:** a node that was `Ready` when the operator said yes, and is not now.
- **The report** says what was there before and after, from what was read.
- **A test** gives a list of snapshots, which is a whole scenario with no cluster.
- **A new snapshot shares what did not change** with the one before it, and holds only what was read again. That is safe because no part of a snapshot can be changed: its slices and maps are not handed out to be written.
- **It is in memory for one run,** and never saved.
- **It holds no secret,** since `--verbose` can print it.

## The phase of a machine

What a machine needs next depends on where it stands: on the old version, with the new Talos installed and not started, cordoned, silent, or done. A phase is a type with behaviour, the state pattern: it says which steps the machine still needs.

- **A pure function reads the phase from the newest snapshot.** It is not stored, so a new sync carries on from what is there.
- **A strategy asks each machine's phase for its steps,** and orders them.
- **It comes with the Talos strategy.** A Kubernetes upgrade needs none, since `talosctl upgrade-k8s` visits the nodes itself and skips what is done.
- **It leaves room for hosts:** probing a server is a gatherer, a host has phases of its own, and a playbook is a step whose `Preview` is its dry run. This plan builds none of that.

## Rules

- **Only what was shown is run.** A branch is declared in the plan and shown with it. Middleware never adds a step.
- **A command is not undone.** A cleanup, such as making a node schedulable again, is a step of its own. It also runs after Ctrl-C.
- **Every step can be run again.** A sync that stopped is carried on by a new one, which gathers again.
- **When a step fails, those that depend on it are held and the others go on.** Sync then exits 1, and names what is done, what is held and the way on.

## One run

```mermaid
sequenceDiagram
  actor O as Operator
  participant C as cluster sync
  participant G as Gatherers
  participant B as Strategies and builder
  participant E as Executor
  participant W as Cluster and providers
  O->>C: autark8s cluster sync ci
  C->>G: gather
  par at once
    G->>W: node versions
  and
    G->>W: DNS records
  and
    G->>W: OpenTofu's plan
  end
  G-->>B: Facts
  alt a guard refuses
    B-->>O: every refusal, each with its way on, exit 1
  else a plan
    B-->>C: SyncPlan
    C->>E: preview
    E->>W: queries, such as talosctl's dry run
    C-->>O: the graph and one question
    O->>C: yes
    loop each step whose needs are met
      E->>W: read live state
      E->>E: middleware and guards
      E->>W: run the command
      E->>W: verify
    end
    Note over E: a failed step holds those that depend on it
    Note over E: Ctrl-C starts no new step but a cleanup
    E-->>O: done, held, and the way on
  end
```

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

## A Talos node, a first sketch

The detail belongs to iteration 4. While `talosctl upgrade` installs, drains, reboots and uncordons in one command, the boxes from the install to the uncordon are that one step, and its exit takes the branch.

```mermaid
flowchart TB
  mark["Annotate the node<br/>with the target version"] --> install["Install the new Talos<br/>beside the old"]
  install --> cordon[Cordon] --> drain[Drain]
  drain -- ok --> reboot[Reboot] --> wait{"Back and Ready?"}
  wait -- yes --> uncordon["Uncordon<br/>clear the annotation"] --> next["The next node"]
  drain -- blocked --> held["Stop the rollout: still on the old Talos,<br/>and a reboot starts the new one"]
  wait -- no --> lost["Stop the rollout:<br/>name the node and its console"]
  held --> report["Machines are held, the annotation stays,<br/>the way on is named"]
  lost --> report
```

## Markers on the nodes

An annotation on a node records intent: who is changing it, and towards which version. It never records progress, which the node's running versions show.

- **The target of an upgrade,** an annotation under `autark8s.org/`, comes with the Talos strategy. It explains a node that a blocked drain left on the old Talos with the new one set to start at the next reboot, and a cluster on two versions. A Kubernetes upgrade needs none.
- **`talosctl` marks its own cordon** with `talos.dev/client-cordoned` ([Talos 1.15](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/constants/constants.go#L1069)). While `talosctl` cordons, sync reads that one and adds none. A node cordoned without it is the operator's, and sync leaves its cordon alone.
- **Set before sync touches the node, and cleared when the node is done.**
- **A marker is a hint.** Sync compares it with what the node runs, which wins. It can't read one while the Kubernetes API is down, and one on a lost node says nothing about whether the node comes back.
- **One package has the constants,** and only it sets, reads and clears them.

## Tests

- Strategies, guards, the builder and the drawing take values and return values.
- Gatherers, the parts of a step and middleware are tested with fakes behind small interfaces.
- The tests that run the command stay, and hold today's behaviour while the core changes.

## The iterations

1. **The core:** facts, strategies, graph and executor, with today's behaviour and output, for `cluster sync` and `cluster upgrade`. When it is too large to review, gathering comes first and the graph second.
2. **The new dry run:** the graph and `--verbose`.
3. **Independent steps go on** after one fails.
4. **Talos as a strategy,** with the first branches: a drain that is blocked, and a node that does not come back. It brings the phases of a node and the annotation with the target version. Its behaviour is designed in [the cluster versions plan](../cluster-versions/design.md).
5. **A cordon of our own, with its annotation,** only when `talosctl`'s is not enough.
