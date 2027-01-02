# Design

Status: approved 2026-12-31

The host, push and Talos steps below are planned. [Cluster plans](../../cluster-plans.md) describes what runs today.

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

## The parts

- **The strategy of `cluster sync`** chains Talos, Kubernetes, the parts of the DNS, files, hosts, machines, commit and push steps, and the bootstrap. Kubernetes, the DNS as one step, files and machines are there.
- **Middleware** is the chain of decorators around each step, and each has one job: reading the live state, the guards, and choosing the branch the plan declared for how the step ended. A failed step holds only those that require success. Gatherers get the time limit the same way.
- **Every command that changes a cluster's files uses the strategies,** so each says the same of a change ([messages](../../cluster-plans.md#messages)). `cluster sync` and `cluster upgrade` do. The others print their own choice today, so some leave out what a sync would warn about ([#1584](https://github.com/a-h-i/autark8s/issues/1584)).
- **Every command shows a plan through one view,** with `--verbose` and `--trace`. OpenTofu's plan, Ansible's dry run and `talosctl`'s are shown with `--verbose` alone. A plan made during the run is shown the same way.
- **A session** opens and removes what lives as long as the run: the private folder, the saved OpenTofu plan and the certificates, one for each use.

## Time limits

- **Each read and step has its own time limit. OpenTofu has none:** a deadline kills the tool, and a killed apply left a volume outside the state ([findings](../cluster-versions/findings.md)).

## A step

[A step](../../cluster-plans.md#a-step) gets one more part, `Observe`: a query just before the command, which reads for the guards. For a Kubernetes upgrade it reads the nodes' versions and etcd's health. `Run` also returns an account of what it did, which only the report uses.

### The states of a step

```mermaid
stateDiagram-v2
  [*] --> Waiting
  Waiting --> Skipped: another path was chosen
  Running --> LeftToYou: push refused
  Waiting --> Running: needs met
  Waiting --> Held: a need is not done, or a guard refused
  Running --> Done: the command ended well, and verified
  Running --> Failed: command failed or sign-in deadline expired
  Running --> Unknown: interrupted or other timeout
```

- **They are the same for every kind of step,** so one pure function gives the next state.
- **Iteration 3.** [The two edge conditions are built](../../cluster-plans.md#a-strategy). Every required order has an edge, even while steps run one at a time. `done` requires success. `ended` waits for any end, including `held`, failure or timeout.
- **Iteration 4.** A step can answer with a name. Edges select the matching path. Steps on the other path end as `skipped` and a join ignores them.
- **No loops.** Waiting and retries stay inside a step. Parallel execution comes later.
- **After Ctrl-C, `Verify` and cleanups get a short time of their own,** since the run's is over.
- **The sync has no state of its own.** Its result follows from its steps.

## The guards

Today's guards, and what they are asked, are on [their page](../../cluster-plans.md#the-guards). What is to come:

- **Before the question every guard is asked,** and every refusal is shown, in the order of the steps. Today one on the whole sync, or on a skipped minor, is shown alone.
- **Just before a step its guards judge what was read then,** not what the steps before it should have left.
- **A lost node, no quorum and no Cilium yet are no guards.** Sync names omitted upgrades and says to sync again after node replacement, quorum recovery or bootstrap. `cluster upgrade` still only reports them.

## The timeline of facts

A run keeps its [facts](../../cluster-plans.md#the-facts) in order already. What is to come:

- **Each `Observe` and `Verify` adds a snapshot from what it read,** with its time and its step.
- **A guard can compare two:** a node that was `Ready` when the operator said yes, and is not now.
- **The report** says what was there before and after, from what was read.
- **A new snapshot shares what did not change** with the one before it, and holds only what was read again.
- **Facts can hold [machine configurations](#machine-configuration) in memory.** Only `--trace` writes a view of the timeline to a file. Sync never reads it back. The list of fields allowed into the trace remains a second guard.

## The trace

[The trace](../../cluster-plans.md#the-trace) grows with the plan: a later read of the live state adds its snapshot, and the trace then also has what each guard answered and each branch taken.

## The phase of a machine

What a machine needs next depends on where it stands: on the old version, with the new Talos installed and not started, cordoned, silent, or done. These are a list of named phases, and one function gives the steps for each.

- **A pure function reads the phase from the newest snapshot.** It is not stored, so a new sync carries on from what is there.
- **A strategy takes the steps of each machine's phase** and orders them.
- **It comes with the Talos strategy.** A Kubernetes upgrade needs none, since `talosctl upgrade-k8s` visits the nodes itself and skips what is done.
- **It leaves room for hosts:** probing a server is a gatherer, a host has phases of its own, and a playbook is a step whose `Preview` is its dry run. The first of it is [`host configure`](#hosts).

## Rules

- **Only what was shown is run.** A branch is declared in the plan and shown with it. Middleware never adds a step.
- **A command is not undone.** A cleanup, such as making a node schedulable again, is a step of its own. It also runs after Ctrl-C.
- **Every step can be run again.** A new sync gathers again and carries on. After a stopped Talos upgrade, repeat `cluster sync`.
- **Failure holds only steps that require success.** [What is said at the end](../../cluster-plans.md#the-end-of-a-run) is built.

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
    Note over E: a failed step holds those that need it done
    Note over E: Ctrl-C starts no new step but a cleanup
    E-->>O: done, held, and the way on
  end
```

## What waits for what

| Sub-plan                            | Waits for                                                                                          | Why                                                                                                                                                                                          |
| ----------------------------------- | -------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [Settle](#resuming-a-talos-upgrade) | nothing                                                                                            | Finish interrupted waits, verification and cleanup before fresh disruption                                                                                                                   |
| etcd snapshot                       | Settle done                                                                                        | One snapshot when a control plane installs Talos, Kubernetes upgrades or a control plane leaves                                                                                              |
| Talos                               | Settle and any required snapshot done                                                              | Control planes before workers. A new Kubernetes minor can need newer Talos                                                                                                                   |
| Kubernetes                          | The snapshot and any planned Talos upgrade done                                                    | When the dry run needs newer Talos, announce the delay and run it just before this step                                                                                                      |
| Files                               | Planned upgrades ended                                                                             | Local writes can go on after failure. They include external-dns, the bridge and issuers. Issuers need no graph of their own                                                                  |
| DNS                                 | Planned upgrades ended, then [each action's needs](#dns)                                           | A failed upgrade need not stop an independent zone                                                                                                                                           |
| Early commit and push               | Files done and [an early push planned](#telemetry)                                                 | Give the gateway time to accept the writer before it starts                                                                                                                                  |
| Wait for Flux or sign-in            | The corresponding push done, or the files already on `main`                                        | A refused push holds the wait. Delivery alone does not prove the change is live                                                                                                              |
| Hosts, before                       | Planned upgrades and Files done, any hosts' sign-in wait ended                                     | A VM needs its bridge and firewall. The API record needs the [proxies](../../networking/api-proxy.md)                                                                                        |
| Control plane leaves etcd           | Snapshot, planned upgrades, Hosts before and any change to the API record done                     | Even without a DNS change, a failed upgrade or host setup must hold the reset                                                                                                                |
| Commit and push of cluster files    | Files and Machines done, and for a running cluster any sign-in wait ended                          | Flux can now apply files that need the new nodes                                                                                                                                             |
| Machines                            | Talos, Kubernetes, Hosts before, a control plane leaving etcd, the API's record and its delegation | A node made on the newer version can't join an older API server. A VM needs its host's bridge. OpenTofu reaches the control planes through the API's name, which leads to the hosts' proxies |
| Hosts, after                        | Files and Machines done, and five minutes since the API's record changed                           | `host configure`: remove obsolete entries only where no defined VM needs them. Clients can still use the old address until its time to live expires                                          |
| Bootstrap                           | each phase for itself, [below](#bootstrap)                                                         | Cilium, the core policies and Flux, on a cluster that Flux does not manage yet                                                                                                               |

### Hosts

**Which hosts does sync check?** Before the question, sync fixes the list of hosts named in the cluster's topology or still holding its machines according to OpenTofu's state. If sync stops after deleting the last machine on a host the cluster has left, the next sync omits that host. What it kept stays until `host configure` runs there directly or as part of another cluster's sync.

**Which runs do machine and network changes require?** Plan these `host configure` steps from the changes to machines and networks even if the dry run shows no change. A control plane move takes two syncs, one for each half.

| Change on a host                                       | When to configure                                        | Which hosts                                                                                          |
| ------------------------------------------------------ | -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| A control plane arrives                                | Before Machines                                          | Its host and every other host with a control plane of this cluster, to add the new backup            |
| A control plane leaves                                 | After Machines and the API record's five-minute lifetime | Its former host and every host that had it as a backup                                               |
| The cluster's first VM arrives                         | Before Machines                                          | Its host, to provide any missing bridge and VLAN port                                                |
| The cluster's last VM leaves                           | After Machines                                           | Its former host, to remove the bridge and VLAN port if unused                                        |
| A running cluster joins, leaves or changes its vSwitch | Before and after Machines                                | Configure the hosts, move the VMs' network cards and restart the VMs, then configure the hosts again |

Give the playbook a cluster's bridge and VLAN port only on hosts where the topology places a VM of that cluster. A host can stay in `hosts` after its last VM leaves.

**Changing networks.** Before the question, show “down for about a minute (estimate)”. Sync accepts the downtime without trying to avoid it. [A move between two vSwitches](../../../docs/procedures/put-a-cluster-on-a-vswitch.md) has not been run yet.

- Clusters share a vSwitch's bridge. If it already exists, there is nothing to add. The checksum still applies.
- For a host's first port on a vSwitch, remind the operator to connect the server at the provider. Disconnect the server from the old vSwitch only after this sync and only if no other cluster on that server uses it.

**What else needs work?** Sync compares one SHA-256 checksum with the one in a file on the host that only root can read. A missing or different checksum calls for a dry run. No answer means unknown and holds what needs that host. A match still misses manual changes and a new autark8s release. Running `host configure` directly finds both.

- Hash everything the playbook receives for that host, including its inventory entry, shared variables, host variables and secrets. This covers the ingest address, resolvers, SSH keys, trusted roots, telemetry password and disk passphrase.
- Take the checksum from the inputs before the run starts. Remove the old checksum at the start. On success write the value taken at the start so an edit during the run still shows up next time.
- Write none if the run kept anything due for removal or used the operator's own `ANSIBLE_INVENTORY`.
- Where machine and network changes require no work on this host and the dry run shows no change, plan a step only if it can write the checksum. Say that it only records the checksum.

**Hosts' password.** In any sync that configures hosts, Hosts waits for Files to succeed and only reads the password. With the operator's own `ANSIBLE_INVENTORY`, make no password and ask for none. The following applies to the project inventory.

- For the project's own ingest, Files makes a missing password even when syncing another cluster.
- Without an ingest, make none.
- For an external ingest, stop before the question if the password is missing. Tell the operator to set `alloy_ingest_password` in `ansible/inventory/group_vars/hosts.sops.yaml`.

**Before the machines.** Wait for each planned upgrade to succeed. A failed upgrade may leave a control plane down. When a lost node rules out the upgrade, hosts still run so the node can come back.

- Run the full `host configure` on one host at a time. A failure stops the next host.
- Before the question, name every cluster whose running VMs a change to the uplink or an attached bridge could interrupt. Ask each whether it can [spare its nodes on that host](#before-a-node-or-host-goes-down).
- Adding a bridge or removing an unused one needs no check. Moving the synced cluster's own VMs to another network also skips this check. The plan shows the accepted downtime.
- Show storage first, including every erase, resize and creation. An erase missing from the preview stops the step.
- Add the bridge, firewall rules and proxy entries. A new proxy can forward to those hosts before its own control plane runs.
- Keep a bridge and its VLAN port while any VM defined on the host is attached to that bridge, whichever cluster owns it. Read the attachment from the libvirt domain definition so stopped VMs count.
- Keep a cluster’s proxy entry, API firewall ports and SELinux labels while a control plane is defined there or a VM's role is unknown. A worker alone needs no proxy.
- Apply both rules to every cluster, including the one being synced. If the host cannot list its machines, keep everything. Say what stayed and for which cluster. For example, “Keep br-vlan4000 and its port. Cluster B's VMs still use them even though B's file no longer names this network. Sync B to move them.”

**Which VMs are control planes?** Count a VM if the topology says so or if a `server` line in `/etc/haproxy/haproxy.cfg` names it without `backup`. Otherwise, a readable file means the VM is a worker. An unreadable file leaves the role unknown. With no file there is no proxy to keep.

**After the machines.** The same host can run again to remove what it kept. Wait for the API record's five-minute lifetime before removing a proxy or dropping it as a backup. If interrupted during that wait, the next sync has no timestamp.

- On a host still on the list, for example where a worker stays, sync may remove the proxy immediately. Clients can have a stale address for up to five minutes.
- On a host the cluster has left completely, the proxy stays too long instead.

**Before the question**, refuse removal of any storage pool a VM on that host still uses. Name the volumes that go and show two syncs. First remove the VMs or move them to another pool, adding it if needed. A move creates empty volumes and copies no data. Then retire the old pool. Replace a control plane as in [a move](#a-control-plane-that-leaves).

**Removing a host.** On a working host, remove its machines from the topology, sync to destroy them, then run `host wipe` and `host remove`. Only a person can distinguish permanent loss from silence. For permanent loss keep `host remove` whole, including forgetting the host's state so OpenTofu can plan.

### One set of node changes

Today [`tofu.Plan`](../../../cli/internal/tofu/plan.go) holds typed resource changes. No fact tells a strategy that a node leaves a host. Sync will read the addresses once into a set of node changes independent of OpenTofu.

Each node change names the node, host and role. A move deletes the node on one host and creates it on another. Read the system disk address even for an unchanged disk. `system` means worker and `system_controlplane` means control plane, even after the node leaves the topology.

- For the VM, system disk, each data disk and configuration, keep the action (made, changed, replaced, deleted or none) and values before and after. The values alone cannot identify a replacement.
- Before is empty on creation and after is empty on deletion. Mark a value known only at apply time as unknown. Never treat it as empty or unchanged.
- Add fields when a reader first needs them. Keep the full machine configuration as one protected value.
- Show unrecognised resources by address. A known resource still counts as changed if only an unread field changed. Show OpenTofu's own plan with `--verbose` without listing unread fields.

Host configuration, guards, leaving etcd and the dry run derive consequences as needed. A bridge change appears as an in-place VM change. Today the reader drops the bridge. With it, sync can infer a restart, downtime and host runs before and after. A VM leaving a host calls for cleanup there. A deleted volume means lost data.

### Machine configuration

Keep the full configurations before and after, secrets included, in memory only. Before comes from OpenTofu state, the last configuration it applied. Manual edits on the node are invisible because [the provider skips the node read](../../research/opentofu-providers.md) with `client_configuration_wo`.

- The configuration type keeps the value behind a function. One method gives access to it so every use can be found by name. Whether the type is generic is for the builder.
- Plant a secret and check that it never appears with any `fmt` verb, wrapped errors, JSON, YAML or log values. Test both exported and unexported struct fields. Expect `(not shown)` for the exported field. For the unexported field check only that the secret stays hidden.
- Today the plan says only `change the config of cp-1`. The plan and trace will use a view listing changed paths such as `machine.kubelet.extraArgs`, never values.

[Provider 0.12.0](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L830-L831) uses `auto`. [Talos 1.15.0](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/internal/server/v1alpha1/v1alpha1_server.go#L267-L291) treats that as `no-reboot`. Applying configuration never reboots a node that is installed. A VM or Talos image change can. A setting can restart the kubelet or API server, or wait for the next reboot.

**Open for iteration 6.** Read Talos's source and try changes on a running cluster to learn which paths have each effect. Until then, list the changed paths without promising which components restart.

### Machines on a host that is not set up

OpenTofu needs libvirt on every host to plan. Normally sync saves the plan before the question. On a new host, `host configure` must install libvirt first.

- For the preview, fill the same set with before values from OpenTofu state and after values from topology. Name the volumes lost in a move and say when the real plan follows.
- After Hosts, compare the planned node changes with the preview. Apply without a second question unless the plan deletes a volume the preview did not name. OpenTofu plans the whole cluster, so this could be on another host. Name the volume, node and host and hold Machines.

### A control plane that leaves

- **It leaves etcd before its VM is deleted,** in a step of its own between the API's record and the machines, as [the runbook](../../../docs/runbooks/move-a-control-plane.md) does by hand: a snapshot, the reset, the member gone, the node deleted.
- **On a retry, do only what remains.** Ask the surviving control planes whether the departing node is still an etcd member. Skip the reset if it has left. Then delete its Kubernetes Node if still present.
- **A guard asks first** that every control plane that stays is `Ready` and a member, and that at least one stays.
- **The reset wipes its disk,** so the dry run always names it.
- **A plan that adds one and removes another is refused,** with the way on: add it, sync, remove the other, sync. OpenTofu would do both in one apply, and the new member has to join first.

### Commit and push

Any strategy can place this step wherever later work needs it. Fetch before the question on every branch to check [`main`, the branch Flux follows](../../../kubernetes/cluster/flux-system/flux-instance.yaml). If the checkout is on another branch or the remote does not answer, say so and leave both commit and push to the operator. The run can exit 0.

- Compare each step's files, including edited topology, with the remote's `main`. Count local changes from any run, committed or not. Ignore differences due only to the remote moving ahead.
- Omit the step if none of its files needs pushing. Unrelated commits alone never trigger a push.
- Only on the `main` branch, if there is something to push and the remote's `main` has commits this checkout lacks, stop before the question. Tell the operator to run `git pull --rebase --autostash`. With nothing to push, go on even if behind.

Before the question, fix each file list. Show the files, message, remote, direct push to `main` and earlier unpushed commits it takes along. Yes or `--apply` covers every push, even when an admin can bypass a pull request rule.

- On the plan's line for each commit an early push takes along, say that Flux will apply its files before the machines are made. That can start Alloy before the gateway accepts it. A committed signal declaration alone leaves `autark8s check` failing until the second push supplies the files.
- Name unrelated edits and leave them alone. Refuse unencrypted secrets. Use the operator's Git identity, signing, hooks and credentials. Never force.
- **Held**, for example while Machines is held, means files stay written and uncommitted.
- **Push failed.** Keep the commit. Fetch again because `main` may have moved during the run. Distinguish no answer, a remote ahead and server refusal. Report “left to you”, hold steps requiring delivery and exit 1. Show how to switch to a new branch for a pull request. The operator keeps the commit and files there and syncs from that branch until the pull request merges.

`cluster bootstrap` uses the step before starting Flux. [Commands that only declare](../declare-and-carry-out/outline.md), `sync --files-only` and `autark8s update` omit it.

**Exception for `host install`.** After yes, write the new passphrase and commit it on any branch. Stop before erasing if the commit fails. Push where allowed, then erase and install even if the push failed. If unpushed, end with a warning that the only copy is in this checkout.

### Telemetry

A separate step waits for Flux to apply files when that is all the next step needs. For telemetry, test sign-in instead. Flux having the commit does not prove the gateway uses it. Both waits have a time limit.

**Before the question**, check the writers that send to the ingest. Limit the check to the cluster being synced and the hosts. Check the hosts even when none needs work. Try each writer's password. When Files still has to make it, send the GET without credentials. Only a 401 then shows the ingest answers.

- **Accepted with the password.** No early push or sign-in wait.
- **401 from the project's ingest.** Where a push is possible, push a missing hash in the order below. If `main` already has it, no push of the hash is needed.
- **No push planned for a missing or unconfirmed hash.** Omit the sign-in wait and warn that telemetry is lost until the hash reaches `main`. This omission does not change the exit code.
- **External ingest.** There is no ingest push or wait. Warn on refusal and go on.
- **No answer or any other response.** Warn and plan neither early push nor wait. Include pending ingest files in the later push if planned.

**Plan a sign-in wait only if a later step in this run needs it.** If the hosts need no work and their hash is missing, still push it where allowed and warn about lost telemetry. Omit the wait.

**Proposed by Iris, 2027-01-02.** Use [`GET /mimir/prometheus/config/v1/rules`](../../../kubernetes/apps/lgtm/ingest/httproute.yaml), a route Alloy uses. Writing would store test data. Only success with credentials proves acceptance. An unknown path could return 404 without checking credentials.

**Untried.** Before building this, try the GET against a running ingest for a tenant with no rules. If it returns 404, choose another read that returns 200 for an empty tenant.

| Writer after a 401 from the project’s ingest | Order of planned pushes                                                    | If planned, wait for sign-in before |
| -------------------------------------------- | -------------------------------------------------------------------------- | ----------------------------------- |
| Hosts                                        | Push a missing hash early. Rest after Machines                             | `host configure`                    |
| Running cluster adding its first signal      | Push a missing hash early. Then tenant, topology and writer files together | Push of writer files                |
| New cluster                                  | Everything once after Machines                                             | Starting its own Flux               |

**During the wait**, retry until sign-in succeeds, even after a lost connection. At the deadline the wait fails, reports the last response or lack of one, and the run exits 1.

Steps waiting only for the test to end still run, even if a refused push held the test. Warn that telemetry is lost until the ingest accepts the password. [Alloy drops a 401](../../research/alloy.md). A new cluster still needs its files on `main` to start Flux.

### etcd

- **Take one encrypted snapshot** for the changes in [the table](#what-waits-for-what). Use [`cluster snapshot take`](../../etcd-snapshots.md) and report its path. Talos installs on workers alone need none.
- **A snapshot that fails holds what waits for it.**
- **Scheduled snapshots need no step of their own.** Sync writes `etcd.backups` of the topology as files, as today, and the push then takes them to Flux.
- **Restoring is never a step.** Which snapshot to go back to, and which control planes are gone, is the operator's to say, and state is lost with it. Where etcd has no quorum, sync names `cluster snapshot restore` as the way on.

### Bootstrap

A cluster whose machines were just made has an API server and nothing else. What `cluster bootstrap` does to it is a sub-plan, with a step for each [phase](../../bootstrap.md#3-the-order-and-why):

| Phase         | Waits for                                                 |
| ------------- | --------------------------------------------------------- |
| Cilium        | Machines, and Files: it is built from the cluster's files |
| Core policies | Cilium                                                    |
| Flux          | Core policies, files on `main` and any sign-in test ended |

- **The strategy plans the phases that are missing.** A phase whose objects Flux manages already is left alone, as today.
- **The Secret `flux-system` is compared on a running cluster too,** since Flux does not manage it: it holds the deploy key and the Git host's keys. Where one differs from the project, the sync has a step that applies it, and the list names which key changes, never its value. So `repo set` and `repo host-keys` need no bootstrap after them.
- **On a new cluster there is no API to ask before the question.** Each planned step's `Observe` looks again once the API answers.
- **A cluster that exists and does not answer gets no bootstrap.** It is not a new one.
- **Only Flux needs delivery to `main`.** If a new cluster's files are missing from `main` and this run will not push them, omit starting Flux. Run Cilium and core policies from local files. Show `autark8s cluster bootstrap <cluster> --only flux` to run after the push. Omitting Flux does not change the exit code.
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
- **`dns.Plan.Actions` gives the changes one by one,** each with those it needs. No command uses it yet.

## What the operator sees

Mark every duration shown in the plan as an estimate.

```text
ci: 8 changes

 1. etcd snapshot
 2. Talos v1.15.0 -> v1.15.1, one node at a time    after 1
      RESTARTS cp-1, cp-2, cp-3, worker-1
 3. Kubernetes v1.37.4 -> v1.37.5                   after 2
 4. Files: 3 written                                after 3 ends
 5. Hosts: host configure host-4                    after 3, 4
      ERASES sdb of host-4
 6. DNS: app zone example.com made and delegated    after 3 ends
 7. Machines: make worker-2 on host-4               after 3, 5
 8. Commit and push directly to origin/main         after 4, 7

Only steps that need a failed step to succeed are held.
```

The list of a sync and `--verbose` are built ([how](../../cluster-plans.md#the-list)). What is to come:

- **Each choice is shown below its step,** with the answer that selects it.
- **An app zone is one line,** though its actions are steps of their own.
- **Without `--verbose`** the steps of each node are folded into one box.

## Talos in cluster sync

Change `talos_version` or `extensions` and run `autark8s cluster sync <cluster>`. One question covers the image changes, restarts, optional drain and downtime. Repeat the command after a stop.

**Before the question**, the guards in `clustersync` check [each Talos upgrade path](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/compatibility/talos_version.go#L120-L148) and [each intermediate and final Kubernetes pairing](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/compatibility/kubernetes_version.go#L79-L102). Refuse unsupported paths and incompatible pairings. For a target unknown to the pinned compatibility package, refuse and name a newer CLI. [Talos 1.15](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/compatibility/talos115/talos115.go#L15-L28) accepts upgrades from 1.13 and Kubernetes ≥1.33.0 and <1.38.99. Show and allow patch downgrades.

**Lower minor.** Refuse and tell the operator to set the file to the higher running version. If only workers moved or the control planes would keep the same etcd minor, also offer manual `talosctl rollback` on the nodes that moved, provided the old image is still in the previous boot slot. Roll back one control plane at a time, then repeat sync. Sync never runs rollback. A completed node needs no further work after rollback. An unfinished install still needs [one reinstall](#resuming-a-talos-upgrade).

Read the running image, upgrade intent and health from the nodes. Take order and role from the topology. Talos needs only the planned schematic from OpenTofu.

Compare each running node's [version](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/runtime/version.go#L42-L48) and [schematic](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/runtime/image_factory_schematic.go#L66-L87) even when OpenTofu plans no changes. Preview the [canonical ID](https://github.com/siderolabs/image-factory/blob/v1.6.0/pkg/schematic/schematic.go#L144-L164) from the [planned YAML](../../../tofu/modules/cluster/main.tf#L28). Register that same content as needed and verify the ID before installation.

### Before a node or host goes down

Talos and later [`host reboot`](https://github.com/a-h-i/autark8s/issues/461) group the nodes going down by cluster. Ask each cluster whether it can spare the group. Require a healthy majority of all [actual etcd voters](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/internal/server/v1alpha1/v1alpha1_server.go#L2073-L2092) without those nodes. Refuse when a cluster normally could spare them but cannot now. With one or two voters, announce downtime for a voter restart and proceed.

`clustersync.Sync` orders the parts. The Talos strategy visits control planes first, then workers, one at a time in file order within each role. Each node supplies only its own steps. `syncplan` runs the declared branches.

1. Check availability. Name an unhealthy voter that prevents the restart. Name and exempt existing workload faults before a fresh disruption.
2. Skip drain by default. With `--drain`, atomically cordon and mark ownership only if schedulable, then drain. On a blocked drain or definite failure, release only sync's cordon and stop the rollout.
3. Ensure the image exists and recheck availability. Only then mark the target under `autark8s.org/`, immediately before running [`talosctl upgrade --drain=false`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/talos/upgrade.go#L217-L249) on one address to install and reboot.
4. Verify the new boot and image. Independently check Kubernetes `Ready` for this boot. [Machine readiness can skip NodeReady](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/runtime/machine_status.go#L389-L419). Require quorum and a healthy returning etcd member where applicable.
5. Release only sync's cordon. Wait for this node's nonterminal pods to be Ready and for [disruption budgets](https://kubernetes.io/docs/reference/kubernetes-api/policy/pod-disruption-budget-v1/) to report the current generation with `currentHealthy >= desiredHealthy`. Unbound replacements without budgets can escape this check.
6. Clear the target before the next node.

On Ctrl-C, release any cordon sync owns where installation has not started. Start no further node and exit 130. On timeout, stop, keep any target and hold Machines and Kubernetes. Name the missing conditions and, for an absent node, its console.

### Resuming a Talos upgrade

Settle interrupted work without fresh disruption before taking a snapshot. Omit Settle when all nodes are stable and Ready with no pending cleanup. Leave any new install or reinstall for the rollout after Settle. Reread live images, targets and cordon ownership, even after losing the client. Annotations record intent only. One package owns them. They are unavailable while the Kubernetes API is down. Settle always requires healthy budgets.

| What sync finds                            | What it does                                                                                                                                                                                                                                                                                                                                                                                      |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Rebooting or silent                        | Wait. Silence alone does not establish loss                                                                                                                                                                                                                                                                                                                                                       |
| Old image running after an install attempt | Wait for [the installer service (`ServicePID`)](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/lifecycle/container.go#L183-L231) to finish. Retry if stable and still old. The service can still be starting when the read finds it absent. [Concurrent calls fail](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/lifecycle/lifecycle.go#L186-L191), so read again |
| Target booted but unready                  | Finish verification and cleanup without reinstalling                                                                                                                                                                                                                                                                                                                                              |
| Snapshot saved or some nodes complete      | Verify completed nodes. Take another snapshot if still needed, then continue with the rest                                                                                                                                                                                                                                                                                                        |
| File set back against a recorded target    | For an allowed target, reinstall the file's image even if running. Preserve the conflict until verification so a second interruption cannot hide it                                                                                                                                                                                                                                               |

### Iteration 4 in order

1. [Count etcd voters](https://github.com/a-h-i/autark8s/pull/2529) when gathering facts. Sync, Kubernetes upgrades and snapshot recovery already use [`clusterhealth.EtcdHealth`](../../../cli/internal/clusterhealth/etcd.go). Reuse it for Talos and move address matching into `clusterhealth`. Display topology names and require unique API identities for writes.
2. Take an etcd snapshot before a Kubernetes upgrade. Share `etcdtake.Take`, health findings and retry advice across upgrades. Keep Kubernetes progress parsing private.
3. Ship the strategy and OpenTofu handover together. Set `ignore_changes = [image]` on `talos_machine`, turn off [`drain_on_upgrade`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L316-L329) and remove its drain kubeconfig. Machines updates the install and config ISOs after the rollout without another restart.
4. Add optional drain with named choices and `skipped`.

Use [`wait.Until`](../../../cli/internal/wait/wait.go) for Talos waits as access, bootstrap, unlock and etcd restore do today. Let `access.Once` read once directly.

**Proof.** The [approved scenarios](iterations/4-talos-scenarios.md) cover command tests and live runs. Check a failed snapshot in a command test. [Earlier runs](../cluster-versions/findings.md#a-talos-upgrade-with-talosctl-outside-opentofu) cover existing nodes and a recreated worker. Also recreate a control plane live and check the declared version and extensions.

## Tests

- Strategies, guards, the builder and the drawing take values and return values.
- Gatherers, the parts of a step and middleware are tested with fakes behind small interfaces.
- The tests that run the command stay, and hold today's behaviour while the core changes.

## The iterations

Iterations 1 and 2, the core and the new dry run, are [built](../../cluster-plans.md).

3. **Independent steps go on** after one fails. Edges require `done` or `ended`. Each DNS action is a sub-plan. [A failed upgrade no longer stops DNS or file writes](../../cluster-plans.md#the-plan-of-cluster-sync).
4. **[Talos as a strategy](#iteration-4-in-order).** Count voters, take a snapshot before Kubernetes upgrades, hand upgrades over to sync and then add optional drain.
5. **Commit and push** as one repeatable step, proven live from `main` and another branch. Include the commit in `host install`.
6. **Hosts and leaving etcd.** First put `Machines()`, `Lines()` and `DeletedVolumes()` on [one set of node changes](#one-set-of-node-changes). Include only the fields they use and introduce the [protected configuration type](#machine-configuration) with its tests. Keep output, behaviour and the existing dry run and guard tests unchanged. The next change adds the view of changed paths. Add the bridge and build node changes from topology and state on new hosts. Run `host configure` before or after Machines or both. Prove a control plane move live with one sync for each half.
7. **Bootstrap as steps:** a cluster is made by one sync, from hosts to Flux, and a running cluster gets changed Git host keys by a sync, both proven live. `cluster bootstrap` moves to the same steps. The quickstart then has one sync for `host configure`, `cluster sync`, `cluster bootstrap` and the pushes between them. Install and unlock the host and add the deploy key at the Git host before that sync. Restart the host afterwards to test it.

**Later**, [`host reboot`](https://github.com/a-h-i/autark8s/issues/461) uses the same availability check.
