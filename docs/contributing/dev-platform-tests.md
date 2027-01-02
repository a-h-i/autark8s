# Use the dev platform for a test or a proof

For anyone who changes autark8s (the CLI, the tools, a project's flow): how to run commands against the dev platform's services, and post the result. The dev platform is installed on the test rig and on the workstation; using it needs no root. [live-proofs.md](live-proofs.md) says when a change needs a run, and which run proves what. Changing `dev-platform/` itself, which needs root, is [Run its tests](../../dev-platform/README.md#run-its-tests) and [sharing the test rig](live-proofs.md#4-sharing-the-test-rig).

## 1. Your own namespace

Each run makes a namespace of its own, named after its branch, and removes it when done. Nothing else needs a lock.

```sh
autark8s-dev namespace create <name> --gateway 10.<n>.<m>.1/24
autark8s-dev service start s3 --namespace <name>
# the commands under test
autark8s-dev namespace rm <name>
```

[dev-platform/README.md](../../dev-platform/README.md) lists the services and their commands.

## 2. The end-to-end script

`mise run e2e`, or `tests/e2e/run services`, does section 1 for you and judges a small project against the services: the project trusts the user's root, keeps its OpenTofu state in the namespace's bucket, pushes to its Git service and reads its OIDC issuer. The header of [tests/e2e/run](../../tests/e2e/run) says each step and how to call it.

- The runner uses Python 3 for deadlines. Each timed step has 40 minutes. On timeout the runner stops the whole process group and performs the usual cleanup.
- **Start a cluster's stage without a terminal,** with `</dev/null`, also inside tmux. In one, `cluster sync` asks its question, and the step fails with `read /dev/stdin: input/output error`.
- A failing step prints `FAIL <step>: <why>` and exits 1. `--break <step>` makes one fail on purpose, to show that the judgement can.
- The namespace and the copy of [fixture-projects/small](../../fixture-projects/small/) are removed on every exit; `--keep` leaves both.
- `services` starts no VM, needs no root and prints no credential, so it runs on a workstation with the published package as on the rig. It refuses a machine that is not ready, and repairs nothing.
- No root is committed: the script writes the file the copy's `trust.roots` names from `autark8s-dev ca show` at run time. The root is the user's, shared by every namespace of theirs.
- **A run that was killed** is cleaned up by the next one of the same user, of any stage: its namespace with the servers, its folders and its snapshots. Logs of failed runs go after three days. Both need `XDG_RUNTIME_DIR` to be set.
- **A run started with `--keep` is left.** The next run names its namespace as kept, with the command that removes the namespace only.
- **A run it can't identify is left too:** `XDG_RUNTIME_DIR` is unset, or the run left no record, as after a reboot. The next run names the namespace and the command that removes it.
- **What a run leaves may hold an etcd snapshot or database file, and the keys that open its Secrets:** remove the `e2e.*` folder under `$TMPDIR` or `/tmp` (which holds the project copy, the age key and the Talos secrets file) and `autark8s-e2e/cp-<namespace>` under `$XDG_RUNTIME_DIR` or `/tmp` as well. The next run names it for a run it can't identify, not for a kept one.

### The `host` stage

`tests/e2e/run host` runs `services`, creates both servers and runs `host pull` on each, then installs both hosts in parallel with `host install`, `host unlock` and `host configure`. Every step prints the time it took.

- **Use it for** a change to the host collection, the install, the CLI's `host` commands or `trust.roots` on a host. It takes about 25 minutes, the installs about 13 of them; for the services alone, run `services`. A role's tasks alone are shown by `mise run host-vm`, the install playbook's by `mise run install-vm`.
- **It judges** four things, each with a `--break` that fails it: `install` (the host answers as AlmaLinux with the SSH key the install recorded, and its volume groups exist, on LUKS where the host file says so), `configure` (a second run changes nothing; the break stops a service), `trust` (the host reaches the namespace's S3 service over HTTPS, the certificate checked against the root `trust.roots` gave it; the break names another root, and the run must fail with curl's untrusted-certificate exit) and `vms` (the libvirt provider reaches both hosts by each host file's `libvirt_uri` in a `tofu plan` of the cluster, and the volume groups exist; the break stops libvirt's daemons).
- **It needs** the repo's tools (`mise install`), `ssh-keyscan` and `openssl`, 26 GiB of available memory and 32 GiB of free disk. The servers take 8 and 16 GiB, with 2 GiB left for the workstation. The dev platform offers only 4, 8, 16 and 32 GiB. The second host needs room for an 8 GiB worker and the `move` stage's 5 GiB control plane plus the host reserve, so it takes 16 GiB and a 96 GiB drive (a sparse file: it takes disk only as the guest writes). It refuses, saying what to do, without them, with a dev platform too old to make the server, and in a session without the group. It downloads Debian's cloud image once into `~/.cache/autark8s-e2e/`.
- The dev platform's `vswitch create` and `vswitch attach` stand in for the provider's private network. Both hosts join VLAN 4000. The cluster plan connects to both libvirt providers, so the host stage installs both servers even when it stops at the plan.
- **Its namespace sits in a documentation range,** a /28 of one of the three, the range the fixture's host address is in and a cluster's namespace needs ([dev-platform/README.md](../../dev-platform/README.md)); a run beside a kept one takes another.
- **It stands in for** what a real host and an adopter's machine differ in, in the copy and never in the fixture: the server's own hardware replaces the host file's stand-in drive and CPUs, the project's admin key is the run's throwaway key, the host's resolver is the namespace's, and the adopter's `HOME` is a folder of the run's, so the install's `known_hosts` line stays out of your `~/.ssh`. Two faults of the platform are stood in for in `vms`: the libvirt provider reads `known_hosts` from the password-file home, so the copy's `libvirt_uri` names the run's file and key (`?knownhosts=`, `&keyfile=`); and the install records only the host's ED25519 key while the provider negotiates others, so the run adds the host's other keys.
- **It uses only its own key:** the adopter's commands run without your SSH agent, askpass or ssh override.
- **It does not prove** the cluster (no VM is made; `plan` only), a reboot followed by an unlock, or real hardware.
- **A failed run** prints `FAIL <step>: <why>`, exits 1 and keeps its logs and the servers' consoles in `$XDG_RUNTIME_DIR/autark8s-e2e/logs-<namespace>/`, saying where.
- **To keep both hosts** for a proof of your own, run it with `--keep`. It ends with lines like these, `<folder>` being the first path:

  ```text
  e2e: kept: namespace e2e-head-0907bf (autark8s-dev namespace rm e2e-head-0907bf), copy /tmp/e2e.YXecRw/project
  e2e: small-host-2: ssh -F /tmp/e2e.YXecRw/home/.ssh/config root@192.0.2.198
  e2e: the host: ssh -F /tmp/e2e.YXecRw/home/.ssh/config root@192.0.2.197
  e2e: its commands, as the run ran them: /tmp/e2e.YXecRw/adopter autark8s host unlock small-host (after a reboot)
  e2e: to remove everything: autark8s-dev namespace rm e2e-head-0907bf && rm -rf -- /tmp/e2e.YXecRw /run/user/1000/autark8s-e2e/cp-e2e-head-0907bf /run/user/1000/autark8s-e2e/e2e-head-0907bf.kept
  ```

  `<folder>/adopter` runs a command in the kept copy as the run does: change the copy's host file, then `<folder>/adopter autark8s host configure small-host --apply`. A later run names a kept namespace as kept, not left over.

### The `cluster` stage

Run `tests/e2e/run cluster` for changes to cluster commands, OpenTofu modules or the manifests the small cluster takes. Allow about 35 minutes including the host stage. It needs the same machine as `host`, plus `flux` and `kubectl` from mise and `getent` from the system. The stage needs no root on the workstation.

The stage uses the namespace DNS service for both nodes and its RFC 2136 driver for the API record. It registers the fixture's Flux deploy key, sets the OIDC issuer and pushes this checkout's `kubernetes/` to the namespace registry. It runs `autark8s cluster sync small --files-only`, then `autark8s cluster sync small --apply`, pushes the copy to the namespace's Git service and runs `autark8s cluster bootstrap small --apply`.

Only in the copy, the digest returned by the push replaces the release signature check. Flux checks the registry certificate against the project root through `certSecretRef`. Only a published release proves the release identity.

Each judgement has a break. For example, `tests/e2e/run cluster --break commit` must exit 1 at the commit step.

| `--break` | What passes                                                                       | What the break changes                          |
| --------- | --------------------------------------------------------------------------------- | ----------------------------------------------- |
| `nodes`   | Both nodes are Ready.                                                             | Pauses the worker VM.                           |
| `flux`    | The Git source has the pushed revision and all five Flux layers are Ready.        | Suspends the apps layer.                        |
| `commit`  | A new commit puts its ConfigMap on the cluster.                                   | Leaves the ConfigMap out of the apps resources. |
| `oidc`    | The API server authenticates a namespace user and its role through a TokenReview. | Requests a different audience.                  |
| `bundle`  | A pod reaches S3 using `autark8s-trust-roots` and gets curl exit 60 without it.   | Uses the public roots for both requests.        |

Use `tests/e2e/run cluster --keep` to work on the cluster. Run the printed `eval` command to use its kubeconfig, then `kubectl get nodes` or `flux get kustomizations -A`. Follow the printed cleanup command when finished. Without `--keep`, even an interrupted run removes the namespace with both servers, their VMs and the vSwitch, the project copy and the run's private runtime files.

### The `cluster-3-cp` stage

`tests/e2e/run cluster-3-cp` runs `cluster` on a copy with three control planes on three hosts ([three.sh](../../tests/e2e/three.sh)). Use it with `--keep` to get a cluster with three control planes to work on, by the printed commands as for `cluster`. For `talosctl`, set `export TALOSCONFIG="$(<folder>/adopter autark8s cluster talosconfig small)"`, with `<folder>` as in the printed `eval` command. It needs what `cluster` needs, with 34 GiB of available memory (the run refuses below that) and 48 GiB of free disk in place of `cluster`'s. Allow about 30 minutes, the host stage about 20 of them.

It judges what `cluster` judges, with three control planes and the worker Ready, and one thing more:

| `--break` | What passes                                                                                         | What the break changes          |
| --------- | --------------------------------------------------------------------------------------------------- | ------------------------------- |
| `etcd`    | etcd has a voting member on each control plane, and the three answer, naming one leader, no errors. | Pauses the third control plane. |

### The `talos-upgrade` stage

`tests/e2e/run talos-upgrade` needs the three hosts of `cluster-3-cp`, the shared live lock and a systemd user manager. Allow about an hour. It builds the copy on Talos v1.14.7 and follows [the Talos procedure](../procedures/upgrade-talos.md) to the fixture's pin. The encrypted snapshot stays in the disposable project. A blocking disruption budget or a webhook that can intercept evictions stops the run.

[The observer](../../tests/talos-upgrade/main_linux.go) checks the node watch for overlapping outages, recovery within 20 minutes and one observed boot ID change per node. It separately checks one host's HAProxy journal for overlapping API outages and all three control planes for unchanged etcd voters and agreement on the leader. Pod readiness times are observations. [The page commands](../../tests/e2e/talos-page) wait between machines. The observer never inserts a wait into the upgrade.

On failure, the last line names the private log folder. The runner keeps the three most recent failures. With `--keep`, follow the printed cleanup command as for `cluster`.

### The `upgrade` stage

`tests/e2e/run upgrade` builds the three control planes of `cluster-3-cp` at Kubernetes v1.36.8, takes them to v1.37.3 with `cluster sync` and a patch of every node, then to v1.37.4 with [`autark8s cluster upgrade`](../procedures/upgrade-kubernetes.md) ([upgrade.sh](../../tests/e2e/upgrade.sh)). Use it for a change to either command, to what `cluster sync` does with `kubernetes_version` or holds of the version skew policy, or to the pinned `talosctl`. It needs what `cluster-3-cp` needs. Allow about an hour: the cluster stage takes about 30 minutes.

The judgements run in the order of the table. Each step's output is in its log.

| `--break`   | What passes                                                                                                                                                                                                              | What the break changes                   |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------- |
| `preview`   | A sync without `--apply` lists the upgrade and the patch, no component restarts and no node has the patch.                                                                                                               | Passes `--apply`.                        |
| `cutoff`    | A sync interrupted after the first API server fails, lists what it finished, applies no patch, names both commands at its end and leaves no `talosctl`. Its `--trace` has the upgrade cut off and the patch not started. | Doesn't interrupt.                       |
| `failed`    | A sync whose `talosctl` is killed after the first API server exits 1. The file it had to write is written, the patch is on no node, and its end has the machines as held and names both commands.                        | Doesn't kill it.                         |
| `carried`   | The next sync upgrades the rest and applies the patch: everything runs v1.37.3 and every node has it. Its `--trace` has both, and the versions before and after.                                                         | Skips the second sync.                   |
| `sync`      | With v1.37.4 in the file, a sync without `--apply` lists the upgrade, `--verbose` shows each change, and no component restarts.                                                                                          | Restarts the worker's kubelet.           |
| `skew`      | A dry run with a patch of every node names the four nodes it moves. With the file on v1.36.8 it is refused, with the patch and without.                                                                                  | Leaves the patch out.                    |
| `dryrun`    | Without `--apply`, the command shows each component's change on each node, names `--apply`, and every node stays.                                                                                                        | Passes `--apply`.                        |
| `interrupt` | Interrupted after the first API server, it fails, lists what it finished on each node and leaves no `talosctl`.                                                                                                          | Doesn't interrupt.                       |
| `resume`    | The next run succeeds, confirms the nodes, names `cluster sync`, and everything runs v1.37.4.                                                                                                                            | Skips the second run.                    |
| `again`     | A run with nothing left to do shows no `update` line and restarts nothing.                                                                                                                                               | Sets the old version in the copy's file. |
| `settled`   | A sync writes the version to the config ISOs and restarts no component, and the next says `small matches its topology: nothing changed`.                                                                                 | Changes the worker's vCPUs in the copy.  |

It doesn't show a kubelet that does not come back, a lost node, or etcd without quorum, which the CLI's tests stand in for, a single control plane, a sync with a yes typed at a terminal, or a node added or made again.

### The `move` stage

`tests/e2e/run move` runs `cluster`, then moves the small cluster's control plane from the first host to the second, which runs the worker, by the commands of [the runbook](../runbooks/move-a-control-plane.md). It needs what `cluster` needs. Allow about 50 minutes: the cluster stage takes about 29, the move about 21, of which 10 are the host changes of step 2, 8 the host changes and the wait for the API name's TTL of step 4, and 1.5 the reset.

The stage runs each runbook command as the adopter and prints it first, so a step's log shows the commands in the order the page gives them. In the copy only, the new control plane has 5120 MiB, so that it fits beside the worker on the 16 GiB server. It has no terminal to answer a prompt: where the runbook answers one yes, it runs the command and then again with `--apply`.

Each judgement has a break, a step that fails with a message that names it.

| `--break` | What passes                                                                                                                              | What the break changes                        |
| --------- | ---------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------- |
| `etcd`    | After the reset, etcd has one member, the new control plane.                                                                             | Skips the reset.                              |
| `nodes`   | The nodes are the new control plane and the worker, both Ready.                                                                          | Pauses the worker VM.                         |
| `flux`    | Every Flux layer is Ready.                                                                                                               | Suspends the apps layer.                      |
| `api`     | The API answers through its name after the old control plane left the topology, and at each host's address after the join and the reset. | Stops HAProxy on the new host.                |
| `disk`    | Before it asks, sync lists the old control plane's system disk and names that control plane as one whose etcd member the disk holds.     | Leaves the old control plane in the topology. |
| `gone`    | The old host has no VM, volume or logical volume of the old control plane.                                                               | Leaves a volume named after it.               |
| `settled` | A `cluster sync` after the move prints `small matches its topology: nothing changed`.                                                    | Changes the worker's vCPUs in the topology.   |
| `replace` | No plan replaces `talos_cluster`, a tainted one included.                                                                                | Taints `talos_cluster` in the state.          |

It also judges, without a break of its own: the join (two voting members at one raft index, the new node's control plane pods Ready, both addresses in each node's static hosts, the proxy on the new host with the old host as a backup) and the DNS records (only the new host's address).

With the old control plane reset and still in the topology, it reads sync's dry run, and fails unless the plan starts the VM again, as the runbook warns. It applies nothing.

The etcd snapshot stays in the run's copy of the project and goes with it, unless `--keep`.

### The `move3` stage

`tests/e2e/run move3` moves one control plane of a cluster with three, by the commands of [the same runbook](../runbooks/move-a-control-plane.md): the new control plane joins on a fourth host and the old one leaves, so etcd keeps three voting members throughout. It needs what `cluster` needs, with 42 GiB of available memory (the run refuses below that) and 48 GiB of free disk in place of `cluster`'s 26 and 32. Allow about 56 minutes: the four installs in parallel and their setup take about 20, the cluster about 8 more, the move about 28, of which 12 are the host changes of step 2 and 12 those of step 4 with the wait for the API name's TTL.

The run works on a copy of [fixture-projects/small](../../fixture-projects/small/) that [three.sh](../../tests/e2e/three.sh) turns into three control planes, so the fixture's secrets are the only secrets and no second cluster name exists. The fixture itself keeps one control plane, and `scripts/check-fixture` does not see the three. Four servers are made:

| Host           | Server         | Runs                                                           |
| -------------- | -------------- | -------------------------------------------------------------- |
| `small-host`   | 8 GiB, 64 GiB  | `small-cp-1`, 6144 MiB: the control plane that leaves          |
| `small-host-2` | 16 GiB, 96 GiB | `small-cp-2`, 5120 MiB, and the worker                         |
| `small-host-3` | 8 GiB, 64 GiB  | `small-cp-3`, 6144 MiB                                         |
| `small-host-4` | 8 GiB, 64 GiB  | nothing until the move: `small-cp-4`, 6144 MiB, its first node |

`small-host-4` is installed and set up with the others, and joins the cluster in the join step's commit: its entry in `hosts` and the new control plane go in together, and the plan makes the host's network and Talos ISO. A background sampler asks each control plane for its etcd status every few seconds from before the join to the end, and the `quorum` judgement reads what it saw: it sees a member that stops answering for about 30 seconds or more: a sample below three is taken again once, 2 seconds later, and only the second counts.

Each judgement has a break, a step that fails with a message that names it.

| `--break` | What passes                                                                                                    | What the break changes                        |
| --------- | -------------------------------------------------------------------------------------------------------------- | --------------------------------------------- |
| `newhost` | The fourth host, which ran no node of the cluster, runs the new control plane after the change that adds both. | Stops the new control plane's VM.             |
| `quorum`  | Every sample found three voting members answering.                                                             | Suspends a control plane for 45 seconds.      |
| `etcd`    | etcd has three voting members, the three remaining control planes, and each answers.                           | Suspends a control plane.                     |
| `nodes`   | The nodes are the three control planes and the worker, all Ready.                                              | Pauses the worker VM.                         |
| `pods`    | Every pod is ready, and stays so for a minute with no container restarting.                                    | Starts a pod that cannot pull its image.      |
| `flux`    | Every Flux layer is Ready.                                                                                     | Suspends the apps layer.                      |
| `api`     | The API answers through its name and at each remaining host's address after the old control plane left.        | Stops HAProxy on the new host.                |
| `disk`    | Before it asks, sync lists the old control plane's system disk and names that control plane.                   | Leaves the old control plane in the topology. |
| `gone`    | The old host has no VM, volume or logical volume of the old control plane.                                     | Leaves a volume named after it.               |
| `settled` | A `cluster sync` after the move prints `small matches its topology: nothing changed`.                          | Changes the worker's vCPUs in the topology.   |
| `replace` | No plan replaces `talos_cluster`, a tainted one included (the `move` stage has the same break).                | Taints `talos_cluster` in the state.          |

It also judges, without a break of its own: the join (four voting members at one raft index, the new node's control plane pods Ready, every control plane's address in each node's static hosts, each host's proxy with its own control plane and the other hosts as backups) and the DNS records (the three remaining hosts' addresses).

With the old control plane reset and still in the topology, it judges sync's dry run as `move` does. The first apply of the join fails with `connection refused` when the new VM boots slowly; the stage then waits a minute, applies again and prints a `finding:` at the end of the run.

### The `lost3` stage

`tests/e2e/run lost3` replaces a lost control plane of a cluster with three, by the commands of [the replace runbook](../runbooks/control-plane-failure/replace-a-control-plane-while-etcd-has-quorum.md). Before the loss it runs the page's quorum check on two control planes, one of them etcd's leader. It then destroys the VM and volumes of `small-cp-1`, the first control plane by name, checks that the page's checks pass and `cluster kubeconfig` reaches the cluster, that the plan of one sync is the five changes the page answers yes to, applies it once, and checks that etcd has three voting members, `small-cp-1` under a new ID, and that an object made before the loss is there, all within 5 minutes of the apply's end. A failed apply fails the run: the page has no retry. `--break quorum` pauses the other of the two control planes asked, and the third stays up, so the check stops on the silence alone. The judgements of what the commands print are tested on output recorded from runs, in [the stage's tests](../../mise-tasks/tests/develop-platform/e2e-lost3). The stage loses the first control plane by name only, never on purpose etcd's leader, and never a disk that failed. It needs what `cluster` needs, with 34 GiB of available memory and 48 GiB of free disk in place of `cluster`'s 26 and 32, and takes about 50 minutes. The run works on the same copy of [fixture-projects/small](../../fixture-projects/small/) as `move3`, on three hosts. A stage has no terminal to answer a prompt: where the runbook answers one yes, the stage runs the command and then again with `--apply`.

| `--break` | What passes                                                                                                                                                                                 | What the break changes                                      |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| `quorum`  | With every control plane up, the page's quorum check goes on for etcd's leader and one other.                                                                                               | Pauses the other one; the third stays up.                   |
| `loss`    | After the loss the two that are left pass the quorum check, the host lists nothing of the lost one, it does not answer, `cluster kubeconfig` reaches the cluster and its node is not Ready. | Leaves the VM in place.                                     |
| `plan`    | The sync's plan is the five changes the page answers yes to.                                                                                                                                | Taints a surviving control plane's domain in the state.     |
| `nodes`   | The nodes are the three control planes and the worker, all Ready.                                                                                                                           | Pauses the worker VM.                                       |
| `pods`    | Every pod is ready, and stays so for a minute with no container restarting.                                                                                                                 | Starts a pod that cannot pull its image.                    |
| `flux`    | Every Flux layer is Ready.                                                                                                                                                                  | Suspends the apps layer.                                    |
| `settled` | A sync after the replacement changes nothing.                                                                                                                                               | Changes the worker's vCPUs in the topology.                 |
| `cilium`  | The worker's Cilium has a backend for the API's Service address at each control plane, and at no other.                                                                                     | Expects a backend at an address that is no control plane's. |

### The `quorum` stage

`tests/e2e/run quorum` shuts off two of three control planes, `small-cp-1` cleanly and then `small-cp-3` by force, and starts them again by the commands of [the page on a stopped VM](../troubleshooting/control-plane-vm-stopped.md). In between it takes the snapshot of the one that is left, as step 1 of [the restore page](../runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md) says. Then it shuts both off again, wipes and recovers the one that is left, and checks that step 1 of the page stops the reader each time. It needs what `lost3` needs. Allow about 35 minutes: the cluster stage takes about 27, the rest about 4.

| `--break`  | What passes                                                                                                                                                 | What the break changes         |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------ |
| `loss`     | With one stopped, etcd names a leader and lists it. With two, the one that is left says `no leader`.                                                        | Leaves the second one running. |
| `snapshot` | `snapshot take --node` saves the one that is left, and warns that it has no leader. Its raft index does not change.                                         | Takes no snapshot.             |
| `start`    | The same three members, by name and ID, answer and name one leader without an error, an object made just before the loss is there, and every node is Ready. | Starts one of the two.         |
| `begun`    | With the one that is left wiped, step 1 says not to start the others.                                                                                       | Skips the wipe.                |
| `alone`    | With it recovered and leading alone, step 1 says not to start the others, and both are still off.                                                           | Skips the recovery.            |

It also judges, without a break of its own, that the recovery pages' commands name both stopped VMs, and that their logs give the reason the page names. It doesn't show what an operator answers in step 1, an old VM coming back after a recovery, a host that doesn't answer, or an out-of-memory kill.

### The `survivor` stage

`tests/e2e/run survivor` cuts off two of three control planes, `small-cp-1` and `small-cp-3`, removes them for good, restores etcd on the one that is left and makes the lost ones again with one sync, by the commands of [the page](../runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md) for lost control planes. It needs what `lost3` needs. Allow about 37 minutes on the test rig. Where the page answers sync yes, the stage runs the command and then again with `--apply`.

| `--break`  | What passes                                                                                                                                        | What the break changes                      |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| `snapshot` | `snapshot take --node` saves the one that is left, warns that it has no leader, and no VM, disk or etcd data changes.                              | Takes no snapshot.                          |
| `gone`     | The page's gate goes on only once no VM and no disk of the lost ones is left.                                                                      | Leaves one disk.                            |
| `recover`  | etcd is healthy with one member, and the API answers with a kubeconfig made after the recovery.                                                    | Skips the recovery.                         |
| `object`   | A ConfigMap made just before the loss is there.                                                                                                    | Doesn't make it.                            |
| `secret`   | A Secret made before the loss has its value.                                                                                                       | Gives it another value.                     |
| `claim`    | A volume claim on the worker is bound and its file is there.                                                                                       | Removes the file.                           |
| `gap`      | A pod on the worker wrote the time every second since before the loss, with no gap over five seconds.                                              | Pauses the worker for half a minute.        |
| `plan`     | The sync's plan makes a VM and a system disk for each lost one, touches no other VM or disk, and neither makes nor replaces `talos_cluster`.       | Leaves `talos_cluster` tainted.             |
| `etcd`     | Within 10 minutes of the sync exactly the three control planes vote, each answers and names one leader, and every node and Kustomization is Ready. | Pauses a new control plane.                 |
| `pod`      | A new pod starts on the worker, with neither its kubelet nor Cilium restarted.                                                                     | Pauses the worker.                          |
| `settled`  | A sync after that changes nothing.                                                                                                                 | Changes the worker's vCPUs in the topology. |

Before the wipe it also judges, without a break of its own, what must stop the reader: a VM that is shut off, a disk left without its VM, and a host that is silent. Nothing in the cluster may change at any of them. It holds the page's rule for the plan to dry runs that start an old VM, meet an old disk and replace `talos_cluster`, and to a copy of the real plan that replaces a system disk; none is applied.

It doesn't show a control plane that restarted before its snapshot, more than one worker, or whether the one that is left can lack the last writes.

#### With dead hosts

`--dead` cuts the power of the lost control planes' servers for good and takes these hosts out by the commands of [the page](../runbooks/remove-a-host-that-is-gone-for-good.md), before the page of the stage goes on ([deadquorum.sh](../../tests/e2e/deadquorum.sh)).

| Run                                                         | What dies                                                                   | Where it goes                                                                        | Memory |
| ----------------------------------------------------------- | --------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ | ------ |
| `survivor --dead moved`                                     | The hosts of both lost ones                                                 | Both to `small-host-4`, new to the cluster                                           | 50 GiB |
| `survivor --dead dropped`                                   | The same                                                                    | Both are dropped                                                                     | 34 GiB |
| `survivor --dead mixed`                                     | The host of the first by name. The other one is lost on a host that answers | The first to `small-host-4`, the other is made again on its host                     | 42 GiB |
| `lost --three --dead moved`, `rebuild --three --dead moved` | The host of the first by name                                               | To `small-host-4`. The other two are lost on hosts that answer, and made again there | 42 GiB |

The judgements of the stage hold for the control planes there must be at the end, and these are added:

| `--break` | What passes                                                                                        | What the break changes               |
| --------- | -------------------------------------------------------------------------------------------------- | ------------------------------------ |
| `dead`    | Sync makes a plan, and it makes only what was moved or lost.                                       | Leaves one dead host in the project. |
| `dropped` | `survivor --dead dropped`: the dropped control planes are in neither the topology nor the cluster. | Leaves their nodes.                  |

With `dropped`, the run also judges by their boot IDs that the sync restarted neither the control plane that is left nor the worker. Without a break of its own, `survivor` also judges that the page's commands reach the control plane that is left within the page's times while the API's name still points at the dead hosts, and logs each time. On the dev platform a dead server's address may fail at once, where a provider's can stay silent.

### The `restore` stage

`tests/e2e/run restore` runs `cluster`, [takes an etcd snapshot](../procedures/take-an-etcd-snapshot.md), wipes the small cluster's only control plane's etcd data, and restores it by the commands of [the runbook](../runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md). It needs what `cluster` needs. Allow about 36 minutes: the cluster stage takes about 30, the restore about 5, of which 1 is the wipe, 1 the recovery and 2.5 the wait for the pods.

The stage runs each runbook command as the adopter and prints it first, so a step's log shows the commands in the order the page gives them. Before the snapshot it makes a ConfigMap and a Secret from a value it knows; after it, a second ConfigMap, the marker.

Each judgement has a break, a step that fails with a message that names it.

| `--break`    | What passes                                                                                                                                                                                               | What the break changes                      |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| `down`       | After the wipe, etcd has no data and waits, and the API does not answer.                                                                                                                                  | Skips the wipe.                             |
| `bootstrap`  | Not a step of the page: with etcd down, sync's dry run neither creates nor replaces `talos_cluster`; the run prints what the plan does.                                                                   | Taints `talos_cluster` in the state.        |
| `recover`    | After the recovery etcd is `Running`, the credentials are made again, the API answers, and etcd has one member.                                                                                           | Skips the recovery.                         |
| `nodes`      | Both nodes are Ready.                                                                                                                                                                                     | Pauses the worker VM.                       |
| `pods`       | Within 10 minutes of the recovery every Deployment, StatefulSet and DaemonSet is at its wanted count and every pod that did not end Failed is Running or Completed, and none restarts in the next minute. | Makes a pod that no node takes.             |
| `flux`       | Flux reconciles `apps` again and every layer is Ready.                                                                                                                                                    | Suspends the apps layer.                    |
| `object`     | The ConfigMap made before the snapshot is back.                                                                                                                                                           | Makes it after the snapshot.                |
| `marker`     | The ConfigMap made after the snapshot is gone.                                                                                                                                                            | Makes it before the snapshot.               |
| `secret`     | The Secret made before the snapshot, from a value the run knows, decrypts to that value. No other Secret is read.                                                                                         | Makes it after the snapshot.                |
| `mint`       | A failed `cluster talosconfig` before the wipe stops the stage at once.                                                                                                                                   | Makes the command fail.                     |
| `nosnapshot` | A missing snapshot stops the stage before the reset: `verify` refuses it.                                                                                                                                 | Deletes the snapshot.                       |
| `sync`       | A `cluster sync` after the restore prints `small matches its topology: nothing changed`.                                                                                                                  | Changes the worker's vCPUs in the topology. |

The snapshot holds the cluster's Secrets. It stays in the run's copy of the project, encrypted, which goes with the run unless `--keep`.

### The `lost` stage

`tests/e2e/run lost` runs `cluster`, takes an etcd snapshot, destroys the VM and the volumes of the small cluster's only control plane on its host, and brings the control plane back on the same host from the project and the snapshot, by the commands of [the runbook](../runbooks/control-plane-failure/recover-every-control-plane-with-a-snapshot.md) and [the procedure](../procedures/start-etcd-from-a-snapshot.md). It needs what `cluster` needs. Allow about 35 minutes: the cluster stage takes about 28, the recovery about 7.

The stage runs each runbook command as the adopter and prints it first. It differs from a reader in these ways: it mints the talosconfig before the loss as well as after; it waits on the API itself, where the page says to repeat the command; it runs `cluster sync` without a terminal and then with `--apply`, where the page answers the prompt `yes`; it judges that every workload is at its wanted count, where the page ends on the reader inspecting the cluster, and lists the `Failed` pods in its log, which the page does not; it waits 45 seconds before it judges the pods, since Hubble Relay takes 30 to connect again, so a pod that is unready only in those seconds goes unseen; it reconciles Flux before it lists the Kustomizations; and the other-host path is not run. The control plane comes back on its own host: the second server holds the worker, and a control plane of the first one's size does not fit beside it. Before the snapshot it makes a volume claim on the worker and writes a file in it once from outside the pod, with a ConfigMap and a Secret from a value it knows; after it, a second ConfigMap, the marker, and 1,500 ConfigMaps made and deleted, so the API's revision moves about 4,500 past the snapshot's; the stage prints the API's revision before and after, and does not observe the kubelet's. The claim's volume is a directory of the worker's disk: the dev platform has no storage class. With the sync's dry run it prints a `finding:` line and the lines of the plan that matter.

| `--break`    | What passes                                                                                                                                                                                               | What the break changes                      |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| `down`       | Step 1 of the page, run on every host, names each control plane while it runs, once it is shut off and when only its disk is left, and nothing of it when it is gone. Then the API does not answer.       | Skips the destruction.                      |
| `bootstrap`  | The page's rule accepts the plan of sync's dry run; after its apply etcd has no data and waits.                                                                                                           | Taints `talos_cluster` in the state.        |
| `recover`    | After the recovery etcd is `Running`, the credentials are made again, the API answers, and every control plane is a voting member of etcd.                                                                | Skips the recovery.                         |
| `scheduling` | The page's check starts a new pod, pinned to the worker, within 2 minutes of the recovery.                                                                                                                | Cordons the worker.                         |
| `nodes`      | Every node is Ready.                                                                                                                                                                                      | Pauses the worker VM.                       |
| `pods`       | Within 10 minutes of the recovery every Deployment, StatefulSet and DaemonSet is at its wanted count and every pod that did not end Failed is Running or Completed, and none restarts in the next minute. | Makes a pod that no node takes.             |
| `flux`       | Flux reconciles `apps` again and every layer is Ready.                                                                                                                                                    | Suspends the apps layer.                    |
| `object`     | The ConfigMap made before the snapshot is back.                                                                                                                                                           | Makes it after the snapshot.                |
| `marker`     | The ConfigMap made after the snapshot is gone.                                                                                                                                                            | Makes it before the snapshot.               |
| `secret`     | The Secret made before the snapshot decrypts to its value. No other Secret is read.                                                                                                                       | Makes it after the snapshot.                |
| `claim`      | The volume claim is bound and its file is there.                                                                                                                                                          | Removes the file.                           |
| `mint`       | A failed `cluster talosconfig` before the recovery stops the stage at once, with the snapshot and every later command untouched.                                                                          | Makes the command fail.                     |
| `nosnapshot` | A missing snapshot stops the stage before sync: `verify` refuses it.                                                                                                                                      | Deletes the snapshot.                       |
| `sync`       | A `cluster sync` after the recovery prints `small matches its topology: nothing changed`.                                                                                                                 | Changes the worker's vCPUs in the topology. |

**With `--three`** the cluster has three control planes on three hosts, as `lost3` has, and loses all of them. The first by name is recovered, and the others join it. It needs 34 GiB. The same judgements hold for every control plane, and one is added, with its own break: `join` passes when etcd has a voting member on each control plane, and each answers and names one leader; the break pauses the third control plane's VM.

**With `--three --one-left broken`** two of the three are lost, `small-cp-1` and `small-cp-3`, and the run overwrites the start of the etcd file of `small-cp-2`. The commands are those of [restoring etcd after quorum is lost](../runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md) for an etcd that can't start: its file is saved, that one is wiped and recovered from the snapshot, and one sync makes the lost ones again. It needs 34 GiB. The judgements of `--three` hold, but for etcd that waits after the sync, and one is added: `left` passes when the page's commands show an etcd that can't start, its file is saved, and etcd waits after the wipe. Its break leaves etcd as it was, which then runs without a leader, and the run must end before the wipe. The page's check that the others are gone is run while they are being lost, not again before the wipe. An etcd without data isn't run here: it only skips the wipe.

The snapshot holds the cluster's Secrets. It stays in the run's copy of the project, encrypted, which goes with the run unless `--keep`.

### The `lost-scheduled` stage

`tests/e2e/run lost-scheduled` shows that a lost cluster comes back from a snapshot its own schedule put in the bucket. It runs `cluster`, turns the schedule on as [`schedule`](#the-schedule-stage) does, waits for a snapshot, and destroys the small cluster's only control plane as [`lost`](#the-lost-stage) does. It then downloads the newest snapshot, and brings the control plane back from that file by the commands of the same pages. Use it for a change to `talos-backup`, to Talos, or to the snapshot commands. It needs what `cluster` needs. Allow about 45 minutes: the cluster stage takes about 30, the rest about 15.

After the recovery it judges what `lost` does, but for the volume claim. Those judgements have their breaks there; these are its own:

| `--break` | What passes                                                                                                                                                                        | What the break changes                         |
| --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------- |
| `decrypt` | `verify` shows the same cluster, revision and time for the file as downloaded and for the plain one that `decrypt` writes.                                                         | Gives the plain file another time in its name. |
| `other`   | While the new control plane waits for a snapshot, `verify` and `restore` refuse this one for a project with another encryption key, and etcd still waits after that.               | Leaves the cluster's own key.                  |
| `next`    | After the recovery two more scheduled snapshots arrive, and `verify` accepts the newest. Two, since the job that the snapshot holds as running could upload one without a new run. | Takes away the job's egress to the store.      |

It also judges that cert-manager issues a new certificate after the recovery. Its last step is `post-quantum` of the `schedule` stage, so `verify` opens a snapshot of each kind of key, with two limits:

- the post-quantum one is the newest in the bucket after a run of the job by hand, and the stage does not tell whether that run or the clock's uploaded it;
- its key is stated under `etcd.backups.recipients`, and is not an admin's.

A run that came due while the cluster was down starts right after the recovery, and can fail while the pods' network comes back. The stage does not count that as a fault: the next runs have to succeed.

The other cluster is the same project with a new encryption key, which is what `verify` tells clusters apart by. No second cluster runs.

### The `rebuild` stage

`tests/e2e/run rebuild` runs `cluster`, destroys the VM and the volumes of the small cluster's only control plane on its host, and makes the cluster usable again from the project alone, with no snapshot, by the commands of [the runbook](../runbooks/control-plane-failure/recover-every-control-plane-without-a-snapshot.md). It needs what `cluster` needs. Allow about 40 minutes: the cluster stage takes about 28, the rebuild about 11, of which 1.5 are the new control plane's start and etcd, 2 the worker (the stage waits two minutes to see that it does not join by itself), 1 `cluster bootstrap` and 3 the wait for Flux. It differs from a reader in these ways: it runs `cluster sync` without a terminal and then with `--apply`, and `cluster bootstrap` with `--apply` directly, where the page answers each prompt `yes` (the page's list of bootstrap's steps comes from `cli/internal/bootstrap/install.go`, not from a run; its rule for accepting the sync plan is enforced by `e2e_survivor_plan_refused` in `tests/e2e/survivor.sh`); it waits on the API itself, where the page says to repeat the command; it deletes the kubeconfig of before the loss first; it prints the nodes after a two-minute wait, a finding that it does not judge; it does not check that no snapshot exists, nor run step 1 against a host that does not answer, nor list the deployments, StatefulSets and DaemonSets, where the page ends on the reader inspecting the cluster; and it judges the Kustomizations and the pods in their own steps.

The stage runs each runbook command as the adopter and prints it first. Before the loss it makes a volume claim on the worker with a file (a directory of the worker's disk: the dev platform has no storage class), a Secret from a value it knows and a certificate that cert-manager issues. In the copy only, it makes the `registry-root` Secret again after `cluster bootstrap`, as the cluster stage does: the pushed digest stands in for the release signature check.

| `--break`   | What passes                                                                                                                                                                                         | What the break changes                      |
| ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| `down`      | Step 1 of the page, run on every host, names each control plane while it runs, once it is shut off and when only its disk is left, and nothing of it when it is gone. Then the API does not answer. | Skips the destruction.                      |
| `bootstrap` | The page's rule accepts the plan of sync's dry run; after its apply etcd has no data and waits.                                                                                                     | Taints `talos_cluster` in the state.        |
| `etcd`      | After `talosctl bootstrap` the API answers, and every control plane is a voting member of etcd.                                                                                                     | Skips `talosctl bootstrap`.                 |
| `worker`    | Within 5 minutes of the kubelet's restart every node is registered.                                                                                                                                 | Skips the kubelet's restart.                |
| `nodes`     | Every node is Ready.                                                                                                                                                                                | Pauses the worker VM.                       |
| `flux`      | Every layer is Ready from the project.                                                                                                                                                              | Suspends the apps layer.                    |
| `pods`      | Every pod is Running or Completed within 10 minutes, and none restarts in the next minute.                                                                                                          | Makes a pod that cannot start.              |
| `lost`      | The volume claim and its volume, the Secret, the certificate and its Secret are gone from the cluster.                                                                                              | Makes the Secret again.                     |
| `data`      | The claim's file is still on the worker's disk.                                                                                                                                                     | Reads another path.                         |
| `sync`      | A `cluster sync` after the rebuild prints `small matches its topology: nothing changed`.                                                                                                            | Changes the worker's vCPUs in the topology. |

**With `--three`** the cluster has three control planes on three hosts, as `lost3` has, and loses all of them. The first by name is bootstrapped, and the others join it. It needs 34 GiB. The same judgements hold for every control plane, and one is added, with its own break: `join` passes when etcd has a voting member on each control plane, and each answers and names one leader; the break pauses the third control plane's VM.

**With `--three --one-left empty` or `broken`** two of the three are lost, `small-cp-1` and `small-cp-3`. The run empties the etcd of `small-cp-2`, or overwrites the start of its file on the VM's disk. The commands of [recreating a cluster](../runbooks/control-plane-failure/recreate-a-cluster.md) come first: they save the file of a broken etcd and wipe that control plane, and the stage goes on at the runbook's sync, which makes the lost ones again. The one that is left is bootstrapped. The judgements of `--three` hold, and one is added: `left` passes when the page's commands show an etcd that has no data or can't start, the file is saved where there is one, and etcd waits after the wipe. Its break leaves etcd as it was. Only `broken` shows that the page's wipe does something: with `empty`, etcd waits before it too. No run shows an etcd that says `Failed`.

### The `deadhost` stages

Three stages cut a server's power for good and bring its cluster back on the hosts that are left, by the commands of [the page](../runbooks/remove-a-host-that-is-gone-for-good.md) and, where the only control plane was on it, of the recovery page it leads to. Each runs `cluster` first and needs what `cluster` needs.

| Stage                  | What dies with the host                      | Where it goes                                                     | Memory |
| ---------------------- | -------------------------------------------- | ----------------------------------------------------------------- | ------ |
| `deadhost`             | One of three control planes, and the worker  | A host new to the cluster, and one it is on already               | 50 GiB |
| `deadhost-snapshot`    | The only control plane, and one of 2 workers | A host new to the cluster; the worker is dropped. With a snapshot | 42 GiB |
| `deadhost-no-snapshot` | The only control plane                       | A host new to the cluster. The worker lives on, with its data     | 34 GiB |

Each stage answers the questions of `host remove` on a terminal, in the page's words. The other commands that ask run without a terminal and then with `--apply`, where the page answers `yes`.

| `--break` | What passes                                                                                                                                   | What the break changes                                         |
| --------- | --------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| `off`     | The dead server doesn't answer, and a sync fails while it is listed.                                                                          | Leaves the server on.                                          |
| `remove`  | Each VM is on the host that was chosen, a dropped one is out of the topology, and neither the project nor the state names the dead host.      | Drops the last VM that should move.                            |
| `plan`    | The sync's plan makes the moved VMs, destroys nothing but a dropped worker's `talos_machine`, and neither makes nor replaces `talos_cluster`. | Taints `talos_cluster` in the state.                           |
| `etcd`    | etcd has the topology's control planes as its voting members, each running on its host and answering.                                         | Pauses the moved one; without a snapshot, skips the bootstrap. |
| `nodes`   | The nodes are those of the topology, all Ready.                                                                                               | Pauses the worker VM.                                          |
| `dns`     | The API's name points at the hosts with a control plane alone, and each passes a connection on.                                               | Adds the dead host's address to the answer.                    |
| `flux`    | Every Flux layer is Ready.                                                                                                                    | Suspends the apps layer.                                       |
| `pods`    | Every workload is at its wanted count, and stays so for a minute with no container restarting.                                                | Starts a pod that cannot pull its image.                       |
| `settled` | A sync after that changes nothing.                                                                                                            | Changes the worker's vCPUs in the topology.                    |
| `object`  | `deadhost`: a ConfigMap made just before the loss is there.                                                                                   | Doesn't make it.                                               |
| `dropped` | `deadhost-snapshot`: the dropped worker is no node of the cluster.                                                                            | Makes its node again.                                          |

`deadhost-snapshot` also judges `object`, `marker`, `secret` and `claim` as [`lost`](#the-lost-stage) does, and `deadhost-no-snapshot` judges `lost` and `data` as [`rebuild`](#the-rebuild-stage) does.

What they don't prove:

- **The last step of the page,** the erased or destroyed drives, is not run: the server only stays off.
- **A dead host that held the whole cluster,** its only control plane and its only worker, was run once by hand, with a snapshot and both moved.
- **A worker with data disks** was run once by hand ([#1670](https://github.com/a-h-i/autark8s/issues/1670)), moved and dropped, with a StatefulSet's volumes on it, and once moved with the primary of a Postgres database of two instances.
- **A dropped control plane** is not run. The spare host is on the cluster's vSwitch from the start, so connecting it at a provider is not run either.
- **An old address that another machine answers on** is covered by the command's own tests alone.

### The `volumes` stage

`tests/e2e/run volumes` runs `cluster` with a data disk on the worker, so the small cluster runs TopoLVM, then makes a volume, tries what TopoLVM's node service account may write, and removes the volume. Use it for a change to TopoLVM's manifests, to how a data disk becomes a volume group, or to the storage classes `cluster sync` writes. It needs what `cluster` needs. Allow about 25 minutes: what it adds to the cluster stage takes under a minute.

| `--break` | What passes                                                                                                | What the break changes                      |
| --------- | ---------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| `ready`   | lvmd is ready on the worker, and the node publishes the data disk's free space.                            | Takes lvmd off the worker.                  |
| `create`  | A claim of the class `any-disk` is bound, its pod keeps a file on it, and the node has one logical volume. | Cordons the worker.                         |
| `scope`   | TopoLVM's node service account may write its own node's Node and volumes, and is refused another node's.   | Deletes the volumes policy's binding.       |
| `remove`  | The volume and its logical volume go with the claim.                                                       | Sets the volume's reclaim policy to Retain. |
| `archive` | No new LVM archive or backup file is in the worker's `/tmp`.                                               | Sets `LVM_SYSTEM_DIR=/tmp` on lvmd.         |
| `log`     | lvmd logged the volume it made and the one it removed, and no error.                                       | Asks for a volume larger than the disk.     |

The data disk is a slice of a volume group, `data`, on a second drive of the worker's host. Another stage gets both with two lines, in the copy and never in the fixture:

- **The drive:** `E2E_DATA_DRIVES=(["small-host-2"]=ssd)` beside the stage's breaks in [run](../../tests/e2e/run). The host's server then has a second drive of that type, 32 GiB, and its host file the volume group `data` on it, encrypted.
- **The disk:** `e2e_data_disk <node> <disk> <GiB>` after the host stage and before the cluster stage. TopoLVM keeps 10 GiB of it free.

### The `schedule` stage

`tests/e2e/run schedule` runs `cluster`, then gives the small cluster a schedule of etcd snapshots by the commands of [the procedure](../procedures/schedule-etcd-snapshots.md), with a run every three minutes and the namespace's S3 service as the store, and takes it away again. Use it for a change to the snapshot job, its access to the Talos API, or what `cluster sync` writes for it. It needs what `cluster` needs.

| `--break`      | What passes                                                                                                                                             | What the break changes                    |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- |
| `arrive`       | Two scheduled snapshots are in the bucket, named after the cluster and the time.                                                                        | Takes away the job's egress to the store. |
| `restarts`     | No node restarted when the schedule was turned on.                                                                                                      | Expects another boot.                     |
| `opens`        | The admin's age key opens one.                                                                                                                          | Uses another key.                         |
| `post-quantum` | With a post-quantum recipient, `verify` accepts the newest snapshot after a run by hand with that key, and `age` does not open it with the admin's key. | Skips the sync.                           |
| `off`          | Without the section the job's namespace and its access to the Talos API are gone, and the snapshots and the credential's file stay.                     | Skips the sync.                           |

It doesn't restore a snapshot, which [`lost-scheduled`](#the-lost-scheduled-stage) does, and the alert is judged in [the `full` stage](#the-full-stage), which has a metrics store.

### The `worker` stage

`tests/e2e/run worker` removes one of two workers from the small cluster, by the commands of [the procedure](../procedures/remove-a-worker.md). Each worker has a data disk, and the one that leaves is alone on a third host. `tests/e2e/run worker-shared` is the same run with that worker on the control plane's host, and judges that the control plane ran through and the host kept what is its. `worker` then takes the emptied host out of the cluster by the commands of [its procedure](../procedures/take-a-host-out-of-a-cluster.md), after trying it once too early, switches the host off and removes its files, as [retiring a host](../runbooks/retire-a-host.md) does: the checks must pass and a sync change nothing. Use it for a change to any of these pages, to what a sync destroys with a worker, to what `host configure` removes when a cluster leaves a host, or to how TopoLVM handles a node that goes. It needs what `lost3` needs. Allow about 55 minutes: the cluster stage takes about 23, the removal 15 to 20, most of it to overwrite the worker's two 20 GiB disks, and, in `worker`, the host's leaving about 7.

Neither has a `--break`. The judgements of the page's lists, of the sync's plan, of the node's finalizer and of the host's leaving are tested on output recorded from a run, in [the stages' tests](../../mise-tasks/tests/develop-platform/e2e-worker), and those of the nodes, Flux, the host and the settled sync are the `move` stage's, which have their breaks.

- **The cordon freezes the lists:** an app made after it prefers the leaving worker, as the app before it did, and its claim must choose the other one.
- **The lists stop the run:** the leaving worker holds two volumes, one of which outlives its claim. After the drain the stage deletes what the page says until the lists are empty, each claim while its pod still waits as `Pending`.
- **The two data disks differ in name and drive type,** so a storage class leaves with the worker, and the lvmd of the worker that stays is replaced. That worker's volume must stay mounted, with its file.
- **It doesn't show** the cluster's last data disk leaving, exclusive CPUs, a drain that a disruption budget blocks, a host that stays in another cluster, or a vSwitch at a provider.

### The `init` stage

`tests/e2e/run init` takes the path of [the quickstart](../quickstart.md) in place of the fixture's copy: `autark8s init`, `host add` from the server's own hardware, `cluster add`, and the worker and the storage block added as the page says. It runs the cluster stage's steps and judgements on that project, then states an ingest, gives the hosts their password and the cluster its credential, takes its signals out again with `cluster signal remove` and a sync, and drops the ingest. It looks at the host's Alloy with no ingest, after a reboot too, with one, and once it is dropped. Use it for a change to a starter file, to what `init`, `host add` or `cluster add` writes, or to how a cluster's or a host's Alloy follows the ingest.

It makes one server of 32 GiB, the quickstart's size, so it needs 34 GiB of available memory and 48 GiB of free disk, what else `cluster` needs, and `gh` signed in, or `GH_TOKEN` set: its release is the highest one GitHub has published. Before the installation it runs `autark8s check` on the project as the commands left it.

| `--break` | What passes                                                                                                                           | What the break changes                 |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------- |
| `quiet`   | With no ingest every Flux layer is Ready, `observability-vars` has both values empty, and the cluster has no Alloy.                   | Makes a namespace `alloy`.             |
| `waits`   | After `observability set --url`, the sync names the credential the cluster lacks, and the cluster stays Ready without Alloy.          | Empties the sync's output.             |
| `runs`    | Once the credential's file is made, a sync gives the cluster an Alloy that is ready on both nodes with the ingest and the credential. | Leaves the push of the credential out. |
| `fewer`   | After `cluster signal remove` of `audit` and a sync, the Alloy on each node runs without it and with the others, by its own API.      | Leaves the push out.                   |
| `none`    | After `cluster signal remove` of the last signals and a sync, Flux takes Alloy off the cluster, and every layer is Ready.             | Leaves the push out.                   |

- **The ingest it states doesn't exist,** so it doesn't show telemetry arriving, nor that a removed signal stops arriving.
- **It differs from the quickstart** in what the dev platform stands in for, as the `host` and `cluster` stages do, and in the DNS record, which `cluster sync` makes.

### The `full` stage

`tests/e2e/run full` brings up a cluster with everything a real project has, and is the stage to add a judgement to when it needs more than `cluster` gives. Use it for a change to certificates, the shared Gateway, the observability stack, or what a cluster's or a host's Alloy sends. Allow about 65 minutes.

It takes the project of `init` and adds to it, before the bootstrap:

- **a public address:** a vSwitch with a subnet of the namespace's, and one address the cluster hands out;
- **a data disk,** so TopoLVM runs, with `any-disk` as the default storage class;
- **DNS and certificates:** a DNS writer, the shared Gateway, and the issuer `letsencrypt-dns01` pointed at the namespace's ACME service, with the user's root in its `ca_roots`.

After the cluster stage's steps and judgements it follows [Observability](../capabilities/observability.md): three buckets in the namespace's S3 service, the cluster as the project's ingest, a look at the stack while it waits for its files, its Secrets, one sync that lists the stack, sign-in through the namespace's OIDC service, and alerts to a receiver in the cluster. The commands make the hosts' password and the ingest's list of users. The cluster sends all four signals.

| `--break`       | What passes                                                                                                                                                                                                            | What the break changes                                  |
| --------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| `certificates`  | `adi-bridge` runs, the issuer is the namespace's ACME service by DNS-01 and is Ready, and the ingest's and Grafana's names have the cluster's address and a certificate below the user's root.                         | Stops the ACME service before the certificates' orders. |
| `ingest`        | The stack is Ready with every pod of it, and the ingest refuses a wrong password and keeps a line written with the hosts' own.                                                                                         | Writes with another password.                           |
| `cluster-sends` | Something new of the cluster's metrics, logs and audit log arrives, and a pod's trace.                                                                                                                                 | Takes Alloy off the nodes.                              |
| `alerts`        | An alert of the cluster's, one of Loki's ruler and one of the hosts' reach their tenant's receiver, and `Watchdog` the dead man's switch.                                                                              | Takes away Alertmanager's egress.                       |
| `snapshots`     | With a schedule of etcd snapshots, the expression of `EtcdSnapshotMissing` is false in the cluster's metrics after a run that succeeded, and true once the job has a wrong credential.                                 | Leaves the credential right.                            |
| `sign-in`       | A user of the group `admin` signs in to Grafana and sees the cluster's metrics, logs and trace. A user of neither group doesn't get in.                                                                                | Signs in the user of neither group.                     |
| `tenants`       | A cluster added later is in Grafana with nothing edited at the ingest. Its alert fails nothing without a webhook, and arrives with one. Taken out of the project it leaves Grafana, and the rule it left is reported.  | Leaves the derived files out of the push.               |
| `host-sends`    | Nothing of the host is there until `host configure` runs with the ingest stated; then its metrics and log lines arrive.                                                                                                | Stops the host's Alloy.                                 |
| `retention`     | With nothing stated each store keeps the platform's periods, which were there before it was installed. It keeps those the project states soon after the push, and Tempo still makes metrics from the cluster's traces. | Takes Flux's watch label off the ConfigMaps.            |
| `host-stops`    | After `observability unset` and `host configure` nothing new of the host arrives, and the cluster's metrics still do.                                                                                                  | Starts the host's Alloy again.                          |

- **It needs** 34 GiB of available memory and 80 GiB of free disk, and what else `cluster` and `init` need. It makes one server of 32 GiB, with a control plane of 6 GiB and a worker of 16 GiB.
- **To add a judgement:** a function in [full.sh](../../tests/e2e/full.sh), its step in `e2e_full_stage`, and its `--break` in [run](../../tests/e2e/run). Write it against a cluster kept with `--keep`. `host-stops` stays last, as it leaves the host's Alloy off.
- **The stack's memory requests are lowered in the run's project.** At the platform's they add up to about 21 GiB. The stage shows nothing about the stack's size.
- **The cluster runs the released DNS driver,** as a cluster pulls it by its version. The commands run the tree's.
- **The stop is judged with LGTM taken out of the project and nothing pushed,** as `observability unset` refuses while a cluster lists it. The stores stay, to be asked what arrives.
- **What the run's project adds that the starter doesn't write,** so a pass doesn't show that a project without it works: the trusted roots for Grafana's sign-in.
- **It doesn't show:**
  - dashboards: Grafana syncs them from a Git host over HTTPS, and the namespace's Git service is SSH only;
  - a second cluster's own Alloy: the step `tenants` adds the cluster to the project and never builds it, and writes with its password itself;
  - Radar and OpenBao, which a project adds by choice.

## 3. A session older than its group

A session that started before the user joined the group `autark8s-dev` cannot reach the network daemon, even when `id` names the group, and the script refuses. Start a new login session, and run it again.

## 4. Posting the result

Under `Proven live:` in the pull request: the command, where it ran, and its output. A run that shows a step failing, with `--break`, goes there too.

## 5. What it proves, and what not

- **The CLI and the tools** are the tree's own: the script builds the CLI. **The dev platform** is the one installed, which may be the published package: a change to its code is proven by [its live tests](../../dev-platform/tests/) on a source build.
- **A sign that the machine failed, not the change:** `No route to host` once, from a service that had just started. The steps wait for a service to answer, with a limit.

## 6. Why it is not in CI

The end-to-end script is run by hand; no workflow runs it.

- **A hosted runner is too slow and too uneven.** On `ubuntu-latest` (4 vCPUs, 15 GiB) the dev platform's package installs in under half a minute and the services start in seconds, but a Talos control plane in a server is Ready after 161 to 1805 seconds, depending on the runner's CPU. A host install takes 355 to 626 seconds in the existing `install-vm` jobs, so a host and a one-node cluster, with `host configure` (about 210 seconds) and the waits, are estimated at 16 to 48 minutes, with no margin on a slow runner. Only 13 GiB are free, so a 16 GiB server does not fit; a server of 4 or 8 GiB does.
- **The test rig and a workstation already run it,** and the result goes under `Proven live:` in the pull request.
- **Not done, for now:** a hosted-runner job for the `services` stage alone, the test rig as a self-hosted runner, and the `forgejo` fixture for the script (four hosts and three clusters, which no runner holds).
