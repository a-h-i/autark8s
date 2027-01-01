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
- **A command's strategy chains the sub-plans** and gives their order. The one of `cluster sync` asks whether an upgrade is due, and chains Kubernetes, the parts of the DNS, files, hosts, machines, the commit and push, and the bootstrap. The one of `cluster upgrade` always has Kubernetes, and nothing else.
- **The builder** makes the chain into one `SyncPlan`, a dependency graph that can't be changed afterwards. It refuses a cycle, and a plan that a guard refuses.
- **A guard** is a small pure function with one rule. It lets a step go on, or refuses it with the way on ([the guards](#the-guards)).
- **The executor** runs the steps one at a time, in the order of the chain wherever the edges allow it.
- **Middleware** is the chain of decorators around each step, and each has one job: the trace, reading the live state, the guards, and choosing the branch the plan declared for how the step ended. A step without a branch goes the default way: what needs it is held. Gatherers get the trace and the time limit the same way.
- **Strategies, guards and plans are not decorated.** They are pure functions and values that middleware calls, and a wrapper would hide behaviour from their tests.
- **A session** opens and removes what lives as long as the run: the private folder, the saved OpenTofu plan and the certificates, one for each use.
- **`cluster upgrade` has its plan of one step already** ([how it is built](../../cluster-plans.md)). It moves to the gatherers it needs, and takes the edges, the held steps and the guards, as they come. Its words stay.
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

Each rule of today's version skew guard becomes a guard of its own, on the step it is about:

| Guard            | On         | Refuses                                                                                              |
| ---------------- | ---------- | ---------------------------------------------------------------------------------------------------- |
| Version policy   | Machines   | versions that Kubernetes does not support together, once the step is done                            |
| Minor by order   | Machines   | a step that moves a running node to another minor, which only the Kubernetes step does, node by node |
| No skipped minor | Kubernetes | a file two minors or more ahead                                                                      |
| File behind      | the sync   | a file behind a node, when the plan makes and changes no node                                        |

- **The version policy is one rule, not one for each way to break it.** It takes the versions the cluster would have after the step, and knows nothing of upgrades or of the plan.
- **Order is no guard's business.** The Kubernetes sub-plan comes before the machines. Each sub-plan says how it changes the facts, as a pure function, so a guard judges a step by the facts as the steps before it leave them.
- **A lost node, no quorum and no Cilium yet are no guards.** Sync's strategy leaves the upgrade out, says why, and goes on: the machines step is what makes a lost node again. `cluster upgrade` still only reports them.
- **Before the question every guard is asked,** and every refusal is shown. Just before a step, the first refusal holds it.
- **With no node answering, the guards on versions refuse nothing:** recovering a cluster runs through sync.
- **A guard gives its own way on.** Where two refuse at once, the operator gets both, in the order of the steps.

## The timeline of facts

`Facts` are a snapshot that never changes. A run keeps its snapshots in order: the first is what the plan was built from, and each `Observe` and `Verify` adds one, with its time and its step.

- **A guard can compare two:** a node that was `Ready` when the operator said yes, and is not now.
- **The report** says what was there before and after, from what was read.
- **A test** gives a list of snapshots, which is a whole scenario with no cluster.
- **A new snapshot shares what did not change** with the one before it, and holds only what was read again. That is safe because no part of a snapshot can be changed: its slices and maps are not handed out to be written.
- **It is in memory for one run.** Only [`--trace`](#the-trace) writes it to a file, and sync never reads one back.
- **It holds no secret,** since `--verbose` and `--trace` can print it.

## The trace

`--trace <file>` records a run, to find out later what happened and why:

- **What it has,** in order and with times: every snapshot, the plan, each step's state, what each guard answered, each branch taken, and every command with its arguments, its exit code and how long it took.
- **Every tool is started in one place** (`tool.Env.Command`), so no command can be missed.
- **Never the environment, what a command gets on stdin, or the output of a command that decrypts.** Credentials go to tools those ways. A test runs a sync with known secrets and looks for them in the file.
- **Only the operator can read the file.** It names hosts, addresses and domains, and sync says so when it writes one.
- **It is written as the run goes,** so a sync that is killed leaves what it had.

## The phase of a machine

What a machine needs next depends on where it stands: on the old version, with the new Talos installed and not started, cordoned, silent, or done. These are a list of named phases, and one function gives the steps for each.

- **A pure function reads the phase from the newest snapshot.** It is not stored, so a new sync carries on from what is there.
- **A strategy takes the steps of each machine's phase** and orders them.
- **It comes with the Talos strategy.** A Kubernetes upgrade needs none, since `talosctl upgrade-k8s` visits the nodes itself and skips what is done.
- **It leaves room for hosts:** probing a server is a gatherer, a host has phases of its own, and a playbook is a step whose `Preview` is its dry run. The first of it is [`host configure`](#hosts).

## Rules

- **Only what was shown is run.** A branch is declared in the plan and shown with it. Middleware never adds a step.
- **Nobody edits the project during a sync,** as with OpenTofu. Sync's help says so, and nothing checks it.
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
- **First a guard:** a dry run of the host's setup says whether something is missing. The steps that need the host are then held, and the way on is `autark8s host configure <host>`.
- **Then a step,** which is the whole `host configure`. It does what the topology entails, so a sync has no smaller version of it.
- **Each host is set up once, and the strategy says when:** before the DNS and the machines where a host gets a control plane or a node, after them where it loses its last control plane. Set up too early, that host would lose its proxy while the API's record still names it.
- **The sync shows each host's dry run, its storage plan first.** Making the drives match can erase them, so the short dry run always names what would be erased, resized or created.
- **It acts for every cluster of the host.** Where another cluster's proxy or bridge changes too, it was behind the topology, and is now in line. The dry run shows it.

### Machines on a host that is not set up

OpenTofu connects to libvirt on each host when it plans, and `host configure` installs libvirt. So on a new host its plan can't be made before the question.

- **The preview then lists the VMs from the topology,** and says that OpenTofu's plan follows once the host is set up.
- **After the hosts' step sync makes the plan,** and applies it when it only does what the preview listed. Anything more is shown and asked, and with `--apply` it holds the step.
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

- **The strategy plans the phases that are missing.** A phase whose objects Flux manages already is left alone, as today, so a sync of a running cluster has none of them.
- **On a new cluster there is no API to ask before the question.** The plan then has all three phases, and each step's `Observe` looks again once the API answers.
- **A cluster that exists and does not answer gets no bootstrap.** It is not a new one.
- **A push that fails holds the Flux step alone.**
- **What it needs is checked before the question:** the age key, and the SSH keys of the Git host. That the deploy key is on the repository can't be seen from here before Flux tries it.
- **`cluster bootstrap` stays,** on the same steps: `--only security` is the way back for a cluster that has cut itself off.

### DNS

The DNS strategy makes a sub-plan for each action, and gives each its own order:

| Action                                                       | Waits for                                                        |
| ------------------------------------------------------------ | ---------------------------------------------------------------- |
| Make a zone                                                  | nothing                                                          |
| Write a record and its marker                                | its zone                                                         |
| Delegate a zone from its parent                              | its records, and the parent's zone: a name resolves from then on |
| Grant the cluster's writer a zone                            | the zone                                                         |
| Change the addresses in the API's record                     | its zone, and Hosts before                                       |
| Delete a record the cluster no longer wants, then its marker | Machines, and what replaces the record                           |

- **An app zone that fails holds only what is below it.** Today it stops the machines too.
- **A record and its marker stay one action,** since the marker says whose the record is and has to come first.
- **external-dns makes the apps' records,** not sync.
- **Today `dns` applies its whole plan in one call,** zone by zone. It gives its actions one by one from iteration 3.

- **The strategy of `cluster sync` has these edges.** A new kind of change is a sub-plan and its place in that chain. A need for a part that is not in this plan is met.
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

- **A numbered list, in the order the steps run,** with what each one waits for. A branch is shown below its step, as `if it fails:`.
- **An app zone is one line,** though its actions are steps of their own.
- **What erases, wipes or restarts** is said again just above the question.
- **Always named:** what deletes data or restarts a node, shorter retention, TopoLVM or the trust bundle going away, a control plane whose loss can break quorum, and each DNS change. An OpenTofu change that sync does not know is printed as it is.
- **The runbooks that tell the operator to read the plan** move to `--verbose` in the same iteration.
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
- **A target that is not what the node runs is always said,** also when the file was set back: any reboot can still start the new Talos. The way on is to finish, or `talosctl rollback`. Sync does not clear it because the node matches the file.
- **A marker is a hint.** Sync compares it with what the node runs, which wins. It can't read one while the Kubernetes API is down, and one on a lost node says nothing about whether the node comes back.
- **One package has the constants,** and only it sets, reads and clears them.

## Tests

- Strategies, guards, the builder and the drawing take values and return values.
- Gatherers, the parts of a step and middleware are tested with fakes behind small interfaces.
- The tests that run the command stay, and hold today's behaviour while the core changes.

## The iterations

0. **A sketch that is thrown away:** done. What it showed is in this page.
1. **The core,** with today's behaviour and output. `cluster upgrade` is on it, with a step, a plan and what runs it. `cluster sync` follows with every step waiting for the one before it, as today. It brings the facts and their gatherers, the edges with their order and the refusal of a cycle, the states of a step beyond done and failed, the guards, the middleware, the timeline and the session.
2. **The new dry run:** the numbered list, `--verbose` and `--trace`.
3. **Independent steps go on** after one fails: the edges become those of the table above, each DNS action is a sub-plan, and the guard on the hosts comes with them.
4. **Talos as a strategy,** with a blocked drain and a node that does not come back. It brings the phases of a node and the annotation with the target version. The etcd snapshot comes with it, for both upgrades.
5. **The hosts as steps:** sync runs `host configure` where a host differs from the topology, before or after the machines. Moving a control plane is then an edit of the topology and a sync for each half of the move, proven live. The step that takes a control plane out of etcd comes with it.
6. **Commit and push as steps.** They come before the bootstrap, which needs them, and are proven live from `main` and from another branch.
7. **Bootstrap as steps:** a cluster is made by one sync, from hosts to Flux, proven live. `cluster bootstrap` moves to the same steps.
8. **A cordon of our own, with its annotation,** only when `talosctl`'s is not enough.
