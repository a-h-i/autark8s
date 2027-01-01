# Design

Status: approved 2026-12-31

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

- **Gather** runs queries, at once where one does not need another's answer ([the order](#what-is-gathered)). Every answer is kept with its own error.
- **A strategy** is a pure function from the facts to a decision, which is a value, or to nothing. Kubernetes and Talos decide this way. `dns`, `entail` and `tofu` already read and decide in one call, so their plans are gathered as they are, and a small adapter turns each into a step.
- **A strategy can be made of others, to any depth, and gives their order.** A strategy inside it knows nothing of its neighbours, so another command can use it in another order. One that has nothing to do keeps its place: what waits for it waits for what it waits for.
- **The builder computes the graph from that order.** It refuses a cycle at any level, a name that no strategy has, and two of one name.
- **A command's strategy chains the sub-plans** and gives their order. The one of `cluster sync` asks whether an upgrade is due, and chains Kubernetes, the parts of the DNS, files, hosts, machines, the commit and push, and the bootstrap. The one of `cluster upgrade` always has Kubernetes, and nothing else.
- **The builder** makes the chain into one `SyncPlan`, a dependency graph that can't be changed afterwards. It refuses a cycle, and a plan that a guard refuses.
- **A guard** is a small pure function with one rule. It lets a step go on, or refuses it with the way on ([the guards](#the-guards)).
- **The executor** runs the steps one at a time, in the order of the chain wherever the edges allow it.
- **Middleware** is the chain of decorators around each step, and each has one job: reading the live state, the guards, and choosing the branch the plan declared for how the step ended. A step without a branch goes the default way: what needs it is held. Gatherers get the time limit the same way.
- **Every step can carry messages,** each a warning or information. Some are known when the plan is made, such as the volumes that go with TopoLVM, and are shown before the question. Others come out of the run, such as a node that is not `Ready` after an upgrade, and are shown with the step's end.
- **A step may have messages and nothing to run.** A strategy returns one where it plans no change: a missing credential is why there is none. It gets no number and does not count as a change, nothing waits for it, and it can't fail or be held. A plan of nothing else has nothing to change, and asks nothing.
- **Commands print no message of their own about a change,** so each command that uses a strategy says the same. An error is the step's own, or a guard's refusal, and the same view shows it.
- **Every command shows a plan through one view,** with `--verbose` and `--trace`. The view has steps that mean something to the operator, such as `make worker-2 on host-4`, never what a tool prints. OpenTofu's plan, Ansible's dry run and `talosctl`'s are shown with `--verbose` alone. A plan made during the run is shown the same way.
- **Strategies, guards and plans are not decorated.** They are pure functions and values that middleware calls, and a wrapper would hide behaviour from their tests.
- **A session** opens and removes what lives as long as the run: the private folder, the saved OpenTofu plan and the certificates, one for each use.
- **Both commands run on plans of steps already** ([how they are built](../../cluster-plans.md)): the facts, the needs and their order, held steps, the guards and the middleware are there, each in the form `cluster sync` needs today. `cluster upgrade` takes the facts and the guards as it needs them. Its words stay.
- **`--check` and `--files-only`** stay outside the planner.

One part decides at each moment:

| Moment                             | Who decides                                   |
| ---------------------------------- | --------------------------------------------- |
| Which steps exist, and their order | the command's strategy, before the question   |
| Whether one starts                 | its guards                                    |
| How it ended                       | the step                                      |
| What comes next                    | the executor, from the graph and how it ended |

`syncplan` knows no facts, and a decision holds no function, so both can be written and tested simply:

```go
package syncplan

type Step struct {
  ID, Title string
  Lines     []string
  Needs     []string
  Preview   func(context.Context) error // before the question
  Guard     func(context.Context) error // observes, then asks the guards
  Run       func(context.Context) error
  Verify    func(context.Context) (State, error)
}
```

`clustersync` has the one place where a decision gets these functions.

## What is gathered

| Round | Reads                                                                                                                              | When it fails                                       |
| ----- | ---------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| 1     | the project's files; then the DNS, the rendered files (they need the DNS drivers' answers), the Kubernetes CA, and OpenTofu's plan | sync ends before the question                       |
| 2     | the version of each node that OpenTofu's plan does not make                                                                        | a silent node is a fact: recovery runs through sync |
| 3     | etcd's quorum, when an upgrade is due; TopoLVM's volumes, when the files remove it                                                 | said, and judged as today                           |

- **Two queries change something:** `tofu init` can rewrite the lock file in the project, which sync names, and `talosctl`'s dry run pulls images to the nodes.
- **Each read and step has its own time limit. OpenTofu has none:** a deadline kills the tool, and a killed apply left a volume outside the state ([findings](../cluster-versions/findings.md)).
- **Facts hold no secret.** The DNS plan holds drivers with their credentials, so the fact is a summary of it, and the plan itself stays with its step.

## A step

A step has one command and the queries around it:

| Part      | Kind    | When                    | For a Kubernetes upgrade                              |
| --------- | ------- | ----------------------- | ----------------------------------------------------- |
| `Preview` | query   | before the question     | `talosctl`'s dry run                                  |
| `Observe` | query   | just before the command | the nodes' versions and etcd's health, for the guards |
| `Run`     | command | after the guards        | `talosctl upgrade-k8s`                                |
| `Verify`  | query   | after the command       | the version of each kubelet                           |

- **A `Preview` that fails ends the sync before the question,** as today, with the way on.
- **A command returns its error and an account of what it did,** which only the report uses.
- **`Verify` fails on what fails today,** a kubelet on another version. A node that is not `Ready`, or a read that failed, is a warning on a step that is done.

### The states of a step

```mermaid
stateDiagram-v2
  [*] --> Waiting
  Waiting --> Running: needs met
  Waiting --> Held: a need is not done, or a guard refused
  Waiting --> NotStarted: Ctrl-C
  Running --> Done: the command ended well, and verified
  Running --> Failed
  Running --> Unknown: interrupted or timed out
```

- **They are the same for every kind of step,** so one pure function gives the next state.
- **Only a command that ended well can be `Done`.** An upgrade that stopped at the manifests shows every kubelet on the new version, so a check can't tell. `Verify` then informs the report, and the way on is `cluster upgrade`, then `cluster sync`.
- **`Unknown` holds what waits for it,** as `Failed` does.
- **After Ctrl-C, `Verify` and cleanups get a short time of their own,** since the run's is over.
- **The sync has no state of its own.** Its result follows from its steps.

## The guards

Today's guards, and what they are asked, are on [their page](../../cluster-plans.md#the-guards). What is to come:

- **Before the question every guard is asked,** and every refusal is shown, in the order of the steps. Today one on the whole sync, or on a skipped minor, is shown alone.
- **Just before a step its guards judge what was read then,** not what the steps before it should have left.
- **A lost node, no quorum and no Cilium yet are no guards.** Sync leaves the upgrade out, says why, and goes on. `cluster upgrade` still only reports them.

## The timeline of facts

A run keeps its [facts](../../cluster-plans.md#the-facts) in order already. What is to come:

- **Each `Observe` and `Verify` adds a snapshot from what it read,** with its time and its step.
- **A guard can compare two:** a node that was `Ready` when the operator said yes, and is not now.
- **The report** says what was there before and after, from what was read.
- **A new snapshot shares what did not change** with the one before it, and holds only what was read again.
- **Only [`--trace`](../../cluster-plans.md#the-trace) writes it to a file,** and sync never reads one back. It holds no secret, since `--verbose` and `--trace` can print it.

## The trace

[Built](../../cluster-plans.md#the-trace). It grows with the plan: a later read of the live state adds its snapshot, and the trace then also has what each guard answered and each branch taken.

## The phase of a machine

What a machine needs next depends on where it stands: on the old version, with the new Talos installed and not started, cordoned, silent, or done. These are a list of named phases, and one function gives the steps for each.

- **A pure function reads the phase from the newest snapshot.** It is not stored, so a new sync carries on from what is there.
- **A strategy takes the steps of each machine's phase** and orders them.
- **It comes with the Talos strategy.** A Kubernetes upgrade needs none, since `talosctl upgrade-k8s` visits the nodes itself and skips what is done.
- **It leaves room for hosts:** probing a server is a gatherer, a host has phases of its own, and a playbook is a step whose `Preview` is its dry run. The first of it is [`host configure`](#hosts).

## Rules

- **Only what was shown is run.** A branch is declared in the plan and shown with it. Middleware never adds a step.
- **A command is not undone.** A cleanup, such as making a node schedulable again, is a step of its own. It also runs after Ctrl-C.
- **Every step can be run again.** A new sync gathers again and carries on. After an upgrade that stopped, `cluster upgrade` comes first.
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
    G->>W: DNS records
  and
    G->>W: OpenTofu's plan
  end
  G->>W: versions of the nodes the plan does not make
  G-->>B: Facts
  alt a guard refuses
    B-->>O: every refusal, each with its way on, exit 1
  else a plan
    B-->>C: SyncPlan
    C->>E: preview
    E->>W: queries, such as talosctl's dry run
    C-->>O: the plan and one question
    O->>C: yes
    loop each step whose needs are met
      E->>W: read live state
      E->>E: guards
      E->>W: run the command
      E->>W: verify
    end
    Note over E: a failed step holds those that depend on it
    Note over E: Ctrl-C starts no new step but a cleanup
    E-->>O: done, held, and the way on
  end
```

## What waits for what

| Sub-plan      | Waits for                                                                                          | Why                                                                                                                                                                                                         |
| ------------- | -------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| etcd snapshot | nothing                                                                                            | Before anything that can cost etcd its state                                                                                                                                                                |
| Talos         | the snapshot                                                                                       | A new Kubernetes minor can need the newer Talos                                                                                                                                                             |
| Kubernetes    | the snapshot, Talos                                                                                | Where the version needs the newer Talos, `talosctl`'s dry run can only pass after it. It then runs just before the step, and the preview says so                                                            |
| Hosts, before | nothing                                                                                            | `host configure`: the cluster's bridge and firewall on a host new to it, and its [API proxy](../../networking/api-proxy.md): the new control plane on its own host, and that host as a backup on the others |
| DNS           | each action for itself, [below](#dns)                                                              | Its actions differ in what needs them                                                                                                                                                                       |
| Files         | nothing                                                                                            | They are written in the project, those of external-dns, the bridge and the issuers included                                                                                                                 |
| Commit        | Files                                                                                              | The files this sync read or wrote for the cluster                                                                                                                                                           |
| Push          | Commit, Machines                                                                                   | Flux applies what is pushed, so the nodes it needs exist first                                                                                                                                              |
| Machines      | Talos, Kubernetes, Hosts before, a control plane leaving etcd, the API's record and its delegation | A node made on the newer version can't join an older API server. A VM needs its host's bridge. OpenTofu reaches the control planes through the API's name, which leads to the hosts' proxies                |
| Hosts, after  | Machines, and five minutes since the API's record changed                                          | `host configure`: the proxy leaves a host that runs no control plane any more, and the others drop it as a backup. Until the record's time to live has passed, clients still come to it                     |
| Bootstrap     | each phase for itself, [below](#bootstrap)                                                         | Cilium, the core policies and Flux, on a cluster that Flux does not manage yet                                                                                                                              |

### Hosts

The API's record names hosts, and the HAProxy on each host answers. A record without its proxy leads nowhere, so both are in the plan.

- **A host whose proxy is set up serves the API before its own control plane runs:** it passes connections to the other hosts. So the record can change as soon as the proxies are ready.
- **It is a step,** which is the whole `host configure`. It does what the topology entails, so a sync has no smaller version of it.
- **Each host is set up once, and the strategy says when:** before the DNS and the machines where a host gets a control plane or a node, after them where it loses its last control plane. Set up too early, that host would lose its proxy while the API's record still names it.
- **The sync shows each host's dry run, its storage plan first.** Making the drives match can erase them, so the short dry run always names what would be erased, resized or created.
- **It acts for every cluster of the host.** Where another cluster's proxy or bridge changes too, it was behind the topology, and is now in line. The dry run shows it.

### Machines on a host that is not set up

OpenTofu connects to libvirt on each host when it plans, and `host configure` installs libvirt. So on a new host its plan can't be made before the question.

- **The preview then lists the VMs from the topology,** and says that OpenTofu's plan follows once the host is set up.
- **After the hosts' step sync makes the plan and applies it,** without a second question: OpenTofu does what the topology declares.
- **One thing stops it there: a volume that the plan deletes and the list did not name.** OpenTofu plans the whole cluster and not the new host alone, so a disk could go that nobody saw. Sync names the volume, the node and the host, and the step is held.
- **The list from the topology names the volumes that go** with a node that moves to the new host.
- **On hosts that are set up nothing changes:** the plan is made before the question and saved.

### A control plane that leaves

- **It leaves etcd before its VM is deleted,** in a step of its own between the API's record and the machines, as [the runbook](../../../docs/runbooks/move-a-control-plane.md) does by hand: a snapshot, the reset, the member gone, the node deleted.
- **A guard asks first** that every control plane that stays is `Ready` and a member, and that at least one stays.
- **The reset wipes its disk,** so the dry run always names it.
- **A plan that adds one and removes another is refused,** with the way on: add it, sync, remove the other, sync. OpenTofu would do both in one apply, and the new member has to join first.

### Commit and push

- **The preview shows both:** the files, the commit's message, the branch and the remote. The one question covers them, and so does `--apply`.
- **The commit has only the files this sync read or wrote for the cluster,** the topology that was edited included. Other changes in the checkout are named and left alone.
- **It refuses a secrets file that is not encrypted.**
- **The push also takes earlier commits of the branch that are not pushed,** so the preview lists them.
- **git runs as the operator has it set up:** their identity, signing, hooks and credentials. No hook is skipped, and nothing is ever forced.
- **It pushes the branch that is checked out.** Flux follows `main` ([`flux-instance.yaml`](../../../kubernetes/cluster/flux-system/flux-instance.yaml)). From another branch, or where `main` takes only pull requests, the Flux step is held until `main` has the files, and sync says so.
- **Nothing to commit or push means neither step.**

### etcd

- **A snapshot is a step before anything that can cost etcd its state:** a Talos upgrade, a Kubernetes upgrade, and a control plane that leaves. It is what [`cluster snapshot take`](../../etcd-snapshots.md) does, and leaves the same encrypted file, which the report names.
- **A snapshot that fails holds what waits for it.**
- **Scheduled snapshots need no step of their own.** Sync writes `etcd.backups` of the topology as files, as today, and the push then takes them to Flux.
- **Restoring is never a step.** Which snapshot to go back to, and which control planes are gone, is the operator's to say, and state is lost with it. Where etcd has no quorum, sync names `cluster snapshot restore` as the way on.

### Bootstrap

A cluster whose machines were just made has an API server and nothing else. What `cluster bootstrap` does to it is a sub-plan, with a step for each [phase](../../bootstrap.md#3-the-order-and-why):

| Phase         | Waits for                                                       |
| ------------- | --------------------------------------------------------------- |
| Cilium        | Machines, and Files: it is built from the cluster's files       |
| Core policies | Cilium                                                          |
| Flux          | Core policies, and Push: from here on Flux applies what git has |

- **The strategy plans the phases that are missing.** A phase whose objects Flux manages already is left alone, as today.
- **The Secret `flux-system` is compared on a running cluster too,** since Flux does not manage it: it holds the deploy key and the Git host's keys. Where one differs from the project, the sync has a step that applies it, and the list names which key changes, never its value. So `repo set` and `repo host-keys` need no bootstrap after them.
- **On a new cluster there is no API to ask before the question.** The plan then has all three phases, and each step's `Observe` looks again once the API answers.
- **A cluster that exists and does not answer gets no bootstrap.** It is not a new one.
- **A push that fails holds the Flux step alone.**
- **What it needs is checked before the question:** the age key, and the SSH keys of the Git host. That the deploy key is on the repository can't be seen from here before Flux tries it.
- **`cluster bootstrap` stays,** on the same steps: `--only security` is the way back for a cluster that has cut itself off.

### DNS

The DNS strategy makes a sub-plan for each action, and gives each its own order:

| Action                                                       | Waits for                                                                       |
| ------------------------------------------------------------ | ------------------------------------------------------------------------------- |
| Make a zone                                                  | its parent zone, when that is made too                                          |
| Write a record and its marker                                | its zone                                                                        |
| Delegate a zone from its parent                              | its records, and its parent's zone and delegation: a name resolves from then on |
| Grant the cluster's writer a zone                            | the zone                                                                        |
| Write the API's record, or change its addresses              | its zone, and Hosts before                                                      |
| Delete a record the cluster no longer wants, then its marker | Machines, and what replaces the record                                          |

- **An app zone that fails holds only what is below it.** Today it stops the machines too. One case stays: where the cluster's own domain is below an app zone that is still to delegate, the API's name does not resolve before that, so the machines wait for it.
- **Each zone is a part of its own, and each delete is apart from its zone.** Zones can wait for each other in either direction, so bigger parts could make a cycle.
- **A record and its marker stay one action,** since the marker says whose the record is and has to come first.
- **external-dns makes the apps' records,** not sync.
- **Today `dns` applies its whole plan in one call,** zone by zone. It gives its actions one by one from iteration 3.

- **The strategy of `cluster sync` has these edges.** A new kind of change is a sub-plan and its place in that chain. A part with nothing to do keeps its place in it, and a name that no part has is refused.
- **While the machines are held, so is the push.** Flux would apply the files before the nodes they need exist. The commit stays local, and the next sync pushes it.

## What the operator sees

```text
ci: 7 changes

 1. etcd snapshot
 2. Talos v1.15.0 -> v1.15.1, one node at a time    after 1
      RESTARTS cp-1, cp-2, cp-3, worker-1
 3. Kubernetes v1.37.4 -> v1.37.5                   after 2
 4. Files: 3 written
 5. Hosts: host configure host-4
      ERASES sdb of host-4
 6. DNS: app zone example.com made and delegated
 7. Machines: make worker-2 on host-4               after 3, 5

What needs a step that fails is held, and the rest goes on.
```

The list of a sync and `--verbose` are built ([how](../../cluster-plans.md#the-list)). What is to come:

- **A branch is shown below its step,** as `if it fails:`.
- **An app zone is one line,** though its actions are steps of their own.
- **Without `--verbose`** the steps of each node are folded into one box.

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
- **A target that is not what the node runs is always said,** also when the file was set back: any reboot can still start the new Talos. The way on is to finish, or `talosctl rollback`. Sync does not clear it because the node matches the file.
- **A marker is a hint.** Sync compares it with what the node runs, which wins. It can't read one while the Kubernetes API is down, and one on a lost node says nothing about whether the node comes back.
- **One package has the constants,** and only it sets, reads and clears them.

## Tests

- Strategies, guards, the builder and the drawing take values and return values.
- Gatherers, the parts of a step and middleware are tested with fakes behind small interfaces.
- The tests that run the command stay, and hold today's behaviour while the core changes.

## The iterations

0. **A sketch that is thrown away:** done. What it showed is in this page.
1. **The core,** with today's behaviour and output: built ([how](../../cluster-plans.md)). Every step waits for the one before it.
2. **The new dry run:** built: [the list](../../cluster-plans.md#the-list) and [the trace](../../cluster-plans.md#the-trace).
3. **Independent steps go on** after one fails: the edges become those of the table above and each DNS action is a sub-plan. The branches come with it, as the plan declares them and the list shows them. Before it, in a pull request of its own that changes no behaviour, the steps carry their warnings and information.
4. **Talos as a strategy,** with a blocked drain and a node that does not come back. It brings the phases of a node, their branches, and the annotation with the target version. The etcd snapshot comes with it, for both upgrades.
5. **The hosts as steps:** sync runs `host configure` where a host differs from the topology, before or after the machines. Moving a control plane is then an edit of the topology and a sync for each half of the move, proven live. The step that takes a control plane out of etcd comes with it.
6. **Commit and push as steps.** They come before the bootstrap, which needs them, and are proven live from `main` and from another branch.
7. **Bootstrap as steps:** a cluster is made by one sync, from hosts to Flux, and a running cluster gets changed Git host keys by a sync, both proven live. `cluster bootstrap` moves to the same steps. The quickstart then has one sync for `host configure`, `cluster sync`, `cluster bootstrap` and the pushes between them. Installing and unlocking the host, committing its passphrase and adding the deploy key at the Git host stay before it, and the restart that tries the host comes after it.
8. **A cordon of our own, with its annotation,** only when `talosctl`'s is not enough.
