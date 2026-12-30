# Findings

What the runs showed, for whoever writes the next page or stage. All on the dev platform.

## The move, one control plane

Run: `tests/e2e/run move`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-move-stage). The move needed no product change.

- **`talos_cluster` changes in place** when the control plane is added and when the old one leaves. No plan replaced it.
- **A sync between the reset and the topology edit starts the old VM again:** its plan changes `libvirt_domain` `running` from `false` to `true`. What the VM then does was not run.
- **The old control plane's system disk leaves through sync alone.** Before it asks, sync lists the disk and names the control plane.
- **What sync could detect:** a control plane that was reset and is still in the topology shows as a `libvirt_domain` plan with `running = false -> true`, for a node that `kubectl get nodes` no longer lists and etcd no longer has as a member. A control plane being added has no domain yet, so its plan is a create, not a start. Sync already reads the cluster for TopoLVM volumes.
- **`autark8s cluster kubeconfig` and `cluster talosconfig` wait for the reset control plane while it is in the topology,** and fail (`dial tcp <old ip>:50000: no route to host`): the runbook says to keep one shell from step 1.
- **The API proxy** can be seen from the workstation, through each host's address (`curl --resolve`) and `ssh`: both proxies answer after the join and after the reset, the old host's proxy stops and loses its config after the old control plane leaves, and the new host's has only the new control plane.
- **The two-server stage has room for a second control plane** at 5120 MiB with a 96 GiB drive on the second server; at 6144 MiB and 64 GiB `host-capacity` fails. The stage grew by about 21 minutes.

## The move, three control planes

Run: `tests/e2e/run move3`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-move3-stage). The move needed no product change.

- **The fixture** is the small one, made three in the run's copy (`tests/e2e/three.sh`): a new fixture would repeat its secrets and its cluster name for a topology no check reads. Four servers: 8, 16, 8 and 8 GiB, so 42 GiB of available memory, 48 GiB of disk and about 56 minutes. The stage refuses below the memory.
- **etcd kept three voting members answering** at every sample, from before the join to the end (388 samples). The join makes four, the reset three again.
- **A host and its first control plane join in one change.** The commit adds the host to `hosts` and the control plane to the pool; the host is installed and on the vSwitch before. The plan makes the host's network, Talos ISO, volumes, domain and Talos machine. The runbook's prerequisite that the new host runs a node is dropped.
- **The first apply of the join once failed** (`connection refused` to the new node's port 50000, while its VM booted): the second apply made the Talos machine. One run in three.
- **`kubectl` through the API name answered `Unauthorized` on 12 of 30 calls** after a control plane had been suspended for 45 seconds by a `--break`: its clock was six minutes behind the host's and rejected a client certificate issued a minute before. It cleared when Talos set the clock.
- **The break `replace`** of the `move` stage taints `talos_cluster`: the plan then says `is tainted, so it must be replaced`, which the stage's check used to miss.

## One of three lost

Run: `tests/e2e/run lost3`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-lost3-stage).

- **One plain `cluster sync` replaces it** under the same name: Talos removes the old member by hostname, and the new VM joins. It did so in four runs by hand, follower and leader, first by name and last, and in the stage with the first by name.
- **[#1027](https://github.com/a-h-i/autark8s/issues/1027) did not appear:** the worker's Cilium listed the API's Service address with a backend at each of the three control planes.
- **No run shows:** a retry after a failed apply; a disk that failed rather than was deleted; a large etcd (the runs held about 20 MB).

## The only control plane lost

Run: `tests/e2e/run lost`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-lost-stage). It needed no product change.

- **Sync makes the VM again and does not bootstrap etcd.** With the VM and its volumes gone, sync's refresh drops them from the state and its plan creates the domain, the system volume and the config ISO. `talos_cluster` is in the state, so no plan creates or replaces it, and after the apply etcd is `Preparing`. The state needed no help: the sync after the recovery changes nothing.
- **The Cilium fault of [#1027](https://github.com/a-h-i/autark8s/issues/1027) appears** after the recovery onto a new VM: Flux's controllers, cert-manager and others crash with `no route to host` until Cilium restarts, and some stay in their restart delay for a few minutes.
- **A volume claim made before the snapshot is bound again with its file.** The data is on the worker's disk and the claim's objects are in the snapshot.
- **A smaller control plane can stall the cluster.** On the second server a control plane of 5120 MiB in place of one of 6144 MiB came back in one run of two with its scheduler evicted by the kubelet, and the cluster did not recover. The cause is not isolated. The stage therefore recovers on the same host.
- **The other host was run once by hand.** The plan then moves the API name's record to the new host, and destroys the cluster's network and Talos ISO on the old host. `host configure <new-host>` comes first. The recovery went as on the same host.

The case without a snapshot is run by `tests/e2e/run rebuild`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-rebuild-stage).

- **Sync makes the VM again and leaves `talos_cluster` alone**, as with a snapshot. `talosctl bootstrap` then starts an empty etcd, and `cluster bootstrap` installs Cilium, the policies and Flux again.
- **The worker does not join the new control plane by itself.** Its kubelet does not make its Node object again, so for two minutes and more the cluster lists the control plane only, and `cluster bootstrap` waits five minutes for two nodes and then fails (seen by hand). Restarting the worker's kubelet registers it, with no reset: its disk, config and certificates are those of the old cluster, whose CAs the Talos secrets bundle keeps.
- **What was lost, read from the cluster:** the volume claim and its volume, a Secret made in the cluster, and a certificate cert-manager issued with its Secret. The claim's file is still on the worker's disk.
- **#1027 did not appear:** after the rebuild every pod was ready and stayed so for a minute, with no Cilium restart.

## Not known

- Whether `autark8s host configure <old-host> --apply` after a control plane came back on another host removes the old host's proxy; the other host was run by hand without it.

## A dead host

Run: `tests/e2e/run deadhost`, `deadhost-snapshot` and `deadhost-no-snapshot`, [the stages' page](../../../docs/contributing/dev-platform-tests.md#the-deadhost-stages).

- **One `cluster sync` is enough,** with `host configure` before it. With one of three lost, the dead member leaves etcd and the new one votes with no step by hand.
- **`host configure` is needed** on a host new to the cluster and on each that runs one of its control planes, whose proxy still names the dead host. On a host with only a worker it changes nothing.
- **An old host that comes back** is the danger: two control planes with one address, and sync saying "No changes".
- **A host that held the whole cluster was run once by hand,** with a snapshot and both VMs moved to one other host: the pages held, in 14 minutes.
- **Not run:** a dead host with data disks or only workers; two clusters on one dead host; a wiped server that joins again under the same name; real hardware.

With `--dead`, `survivor`, `lost` and `rebuild` lose quorum or every control plane together with a host, [the stage's page](../../../docs/contributing/dev-platform-tests.md#with-dead-hosts).

- **A second dead host doesn't stop `host remove`:** it asks only the host it takes out.
- **`kubectl` waits 10 seconds for each dead address of the API's name,** until sync corrects the name; `talosctl` doesn't.
- **Dropping a control plane changes the Talos config of every node that stays,** because each names the address of every control plane. Sync writes their config ISOs again and restarts nothing. Moving keeps the addresses, so it changes no other node.
- **`host configure` needs the package mirrors,** also in its dry run: one run ended there when a mirror did not answer for a moment.

## Quorum lost

By hand on the dev platform, 2026-12-23; the report is a comment on [#1158](https://github.com/a-h-i/autark8s/issues/1158). What the runs showed is in [the scenarios](iterations/3b-quorum-lost.md) and in [decisions.md](decisions.md#a-recovery-page-is-for-a-case-not-a-number-of-control-planes). Starting stopped control planes has a stage since: `tests/e2e/run quorum`.

One survives and the others are gone: `tests/e2e/run survivor`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-survivor-stage), first run 2026-12-28, and a full clean run the same day at 13cc394b on the test rig, in 37 minutes.

- **One sync makes both lost ones again.** Its plan was 8 to add, 1 to change and 2 to destroy, the two being config ISO entries. OpenTofu first lists what is gone as `has been deleted`, which a rule about "every line" must allow for.
- **A new control plane is an etcd learner at first,** so the members are asked again until all vote. Etcd, nodes and Kustomizations were whole 87 to 116 seconds after the sync.
- **Lost VMs that still exist are the trap:** with both shut off the plan starts them, and with only their disks left it makes VMs on the old disks. Nothing in sync stops either; the page's gate and its rule for the plan do.
- **The API comes back host by host.** For about two seconds after the first `ok` another host's proxy can still close the connection (`EOF`), because it learns of the API through its own check.
- **The survivor's state can be saved while the other hosts are silent:** `cluster talosconfig`, `cluster runtime-folder` and the snapshot worked with both hosts' servers stopped, five times of five.
- **An `exec` failed once,** five seconds after the API server started, with a healthy proxy. The cause is not known; the stage waits for one.
- **Runs of the `small` fixture share one Talos cluster ID,** and the public discovery service listed another run's node as a member. A stage that reads `get members` could be confused.
- **Not run:** every control plane's host dead; a rebooted host that brings its control planes back.

All of several are gone: `lost --three` and `rebuild --three`, [the stages' page](../../../docs/contributing/dev-platform-tests.md#the-lost-stage), first run 2026-12-28 on the test rig with the breaks of scenarios 8 and 9, and a full clean run of each the same day at 10342150, in 40 and 43 minutes.

- **The pages held as written.** The plan was 12 to add, 1 to change and 3 to destroy, the three being config ISO entries. Only the first control plane was recovered or bootstrapped, and the others joined by themselves.
- **Time:** with a snapshot 118 to 144 seconds from the recovery to the end of the Cilium restart; without one under two minutes from the bootstrap until all three voted, and about 4 minutes from `cluster bootstrap` until every layer was ready.
- **The worker does not come back by itself** without a snapshot: two minutes after the control planes registered it was not listed, and it was within a minute of its kubelet's restart.
- **Hubble Relay stops being ready for some seconds after the Cilium restart:** the restart ends its connection and it tries again after a fixed 30 seconds. `lost` waits that out before it judges the pods. With one control plane no run has failed on it; that it can happen there is a guess.

One control plane is left, its etcd can't start, and there is a snapshot: `lost --three --one-left broken`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-lost-stage), a full clean run on 2026-12-30 at 9cba7712, in 51 minutes, and its break `left` in 42.

- **A snapshot restores an etcd that was really broken,** not only a healthy one that was wiped: the wipe clears the broken file.
- **The sync after the recovery makes the lost ones as it does beside a survivor:** 8 to add, 1 to change, 2 to destroy, in 29 seconds, and `talos_cluster` is left alone.
- **`talosctl bootstrap --recover-from=""` starts an empty etcd,** read in the source of 1.15.0: an empty path counts as no snapshot. The page builds the path from the cluster's own folder, so it is never empty.
- **The page stops before the wipe where etcd isn't broken:** three minutes after the others were gone, `service etcd` said `Running` with `HEALTH` `Fail`, and the run ended there with nothing wiped.
- **A run in a terminal fails at the first sync:** `cluster sync` asks its question there, and a step can't read the answer. The first try, in tmux, ended so after 43 minutes.
- **Not run:** the same with an etcd that has no data, a snapshot that etcd refuses, a lost one's host that is gone for good.

## The last resort

One control plane is left, its etcd has no data or can't start, and there is no snapshot: `tests/e2e/run rebuild --three --one-left`, [the stage's page](../../../docs/contributing/dev-platform-tests.md#the-rebuild-stage), first run on 2026-12-29 on Talos 1.15.

- **The lost control planes are made before the bootstrap.** `cluster bootstrap` waits until every node of the topology is registered, so it can't finish without them.
- **Sync needs no etcd.** It made both in 26 seconds with no etcd running anywhere, and touched neither `talos_cluster` nor the control plane that was left. One bootstrap, on that one, and the others joined.
- **An etcd with a broken file doesn't say `Failed`.** It says `Waiting`, with `going to restart forever`, and tries again every few seconds. No run has seen `Failed`.
- **An etcd that refused a snapshot looks like one without data:** not registered and `joining`, with the refusal under `ERROR`. The wipe clears it.
- **Etcd's file can be copied off a node whose etcd can't start,** in two seconds for 50 MB. Whether such a copy can be recovered from was not tried.
- **A new cluster's first apply can fail the way the join's did:** `connection refused` on port 50000 while a node booted, one build in three. A second apply went on.
