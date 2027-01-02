# Decisions

## The planner

### Middleware can branch, and only along what the plan declares

- **Decided (the maintainer, 2026-12-31):** middleware does more than let a step run or stop it. It reacts to live results.
- **Decided (the maintainer, 2027-01-02):** named choices and `skipped` come in iteration 4. A join waits only for paths taken.
- **Why:** optional drain is the first choice. A PodDisruptionBudget blocking the built-in drain [left the node cordoned with the new Talos set to start at the next reboot](../cluster-versions/findings.md#when-a-talos-upgrade-fails-and-the-way-back). The plan needs a way on from there. Iteration 3 needs only [the two edge conditions](design.md#the-states-of-a-step). A retry belongs inside a step so the graph stays acyclic.
- **Rejected:** middleware that changes the plan while it runs. `--apply` would then do what nobody saw.

### Decorators around steps and gatherers, and nowhere else

- **Proposed (the line lead, 2026-12-31):** the middleware of a step is a decorator, and gatherers get the same for a time limit and `--verbose`.
- **Rejected:** decorating strategies, guards or plans. Behaviour would hide in a wrapper that a test of the pure function does not see.

### etcd is saved before what can cost it its state, and never restored by a sync

- **Decided (the maintainer, 2027-01-02):** take a snapshot before a Kubernetes upgrade, a control plane Talos install or a control plane leaving. Worker-only Talos installs need none. One that fails holds what waits for it. A restore stays a command of its own.
- **Why:** a restore loses state, and only the operator can say which snapshot to go back to and which control planes are gone.

### Sync judges etcd by its voters and the leader each member sees

- **Decided (the line lead, 2027-01-02):** count each healthy voting ID once. Require a leader on each counted member. When no list answers, [local status and health can still show loss](../../kubernetes-upgrades.md#what-sync-does-with-a-version).
- **Why:** the list needs quorum, while a local status can already show no leader before service health catches up.
- **Rejected:** requiring identical nonzero leaders across reads during an election, or discarding a healthy voter because it answered at two addresses. The list already needed a quorum, and a repeated ID adds no vote.

### Steps that do not depend on a failed one go on

- **Decided (the maintainer, 2026-12-31).** DNS and the files go ahead when an upgrade fails, and the machines are held.
- **Rejected:** stopping the whole sync.

### A run that is not done ends with how each change did

- **Decided (the line lead, 2027-01-02):** `syncplan` draws [the end](../../cluster-plans.md#the-end-of-a-run) from the plan and the results, and `planrun` prints it to standard error, the reasons too. `main.go` does not print an error that is in it again.
- **Decided (the line lead, 2027-01-02):** a plan of one step ends with its reason alone. Steps are counted, not lines, so that a zone on one line can still say `made, but not delegated`.
- **Rejected:** each command draws its own end, or the trace's listener does as steps end, which has no number for what never started.
- **Rejected:** the end on standard output. A script that keeps only standard error would not learn why.

### A part with a title is one line of the list

- **Decided (the line lead, 2027-01-02):** `Part.Title` makes one line of the steps in it, and their titles say how far it came. From outside, `After` names the titled part and never something in it, which keeps its steps together.
- **Cost:** a zone below another also waits for the grant of the one above.
- **Rejected:** one step that says how far it came, since nothing can be asked or held inside it. A key on each step that the list groups by, since nothing then keeps the steps of a line together.

### One part can wait for another to have ended, done or not

- **Decided (the line lead with Bram, 2027-01-02, from the discussion with the maintainer about branches):** an edge, `After`, has [a condition](../../cluster-plans.md#a-strategy): done, the default, or ended, which orders and never holds.
- **Why:** a choice between paths will be a third condition on the same edge, so there is one mechanism and not two.
- **Rejected:** refusing an `After` that goes against the list. Deletes could then not come after the machines.

### Each DNS action is a sub-plan with its own order

- **Decided (the maintainer, 2026-12-31).** Making a zone, delegating it, granting it, and adding, changing and deleting a record are different sub-plans.
- **Why:** they need different things, and different things need them. The API's record needs the hosts' proxies, and an app zone needs only its parent.
- **Proposed (the line lead, 2026-12-31):** deletes come after the machines. Today all DNS comes before them.
- **Rejected:** one DNS step, and one for each zone.

### The Git keys of Flux are part of a sync of a running cluster

- **Decided (the maintainer, 2027-01-01):** a sync brings a changed deploy key or changed Git host keys to the cluster.
- **Rejected:** only `cluster bootstrap --only flux`, as today. After `repo set` a sync would show nothing to do while Flux uses the old keys.

### The hosts are part of the plan

- **Decided (the maintainer, 2026-12-31):** the API's record is worth nothing without the hosts' HAProxy, so a sync has to take the hosts into account.
- **Decided (the maintainer, 2026-12-31):** a sync always runs the full `host configure`, which does what the topology entails.
- **Decided (the maintainer, 2027-01-01):** no guard on the hosts before the step exists. It would only live until the step, no release would have it, and it would miss a host without libvirt, where OpenTofu's plan fails first.
- **Rejected:** a play with only the bridge, the firewall and the proxy. It is a second way to set up a host, which can drift from the first.

### What host configuration may remove

- **Decided (the maintainer, 2027-01-02):** any sync can update another cluster's proxy, but [keep the network](design.md#hosts) that defined machines still use. Only a control plane needs the proxy. Keep everything if the host cannot list its machines.
- **Decided (Ebbe and Rowan, 2027-01-02):** keep both bridge and VLAN port for every attached VM, including stopped VMs and those of other clusters. Today the network role can keep the old bridge but remove its VLAN port. Nodes on different hosts then lose contact until their network cards move.
- **Decided (Ebbe, 2027-01-02, after review):** identify local control planes from topology and [HAProxy's local servers](design.md#hosts). A VM missing from the control plane inventory can be a worker. Treating every such VM as unknown would keep the proxy forever.
- **Why:** edited topology can be ahead of running machines. Applying removals immediately could cut them off. One pass cannot both add what new machines need and wait for old machines to leave.
- **Rejected:** asking DNS adds a read and gives the wrong answer between the record change and VM deletion. Refusing every change to another cluster would block safe additions.

### When to run the playbook

- **Decided (the maintainer, 2027-01-02):** use one [host sequence](design.md#hosts) for joining, leaving or changing a vSwitch. Accept and show the downtime instead of refusing the change or adding steps to avoid it. Mark every duration in the plan as an estimate.

- **Decided (the maintainer, 2027-01-02):** a control plane entering or leaving a host calls for `host configure` on that host and the hosts that add or drop it as a backup.
- **Decided (Ebbe, 2027-01-02):** plan those runs and the bridge and VLAN changes for the first and last VM from the [machine changes](design.md#hosts).
- **Rejected:** relying on the dry run alone. Before the question the departing control plane is still defined, so the preview keeps its proxy and can show no change.

- **Decided (Ebbe and Rowan, 2027-01-02):** limit the [host list](design.md#hosts) to the cluster's topology and the hosts where OpenTofu's state still places its machines.
- **Rejected:** checking every host in the project. One cluster's sync could reconfigure a host unrelated to it and erase data there.
- **Accepted:** an interrupted sync can leave a proxy entry or an open API port with nothing behind it, or an unused bridge.

- **Decided (Ebbe and Rowan, 2027-01-02):** compare a checksum of all [playbook inputs](design.md#hosts). Topology alone misses changes such as a removed SSH key. The storage role adds the disk passphrase to encrypted drives that lack it. A failed or partial run leaves none so sync checks again.
- **Rejected:** previewing every host. Two dry runs took 52 and 77 seconds on a CI VM. There is no measurement on a real server. The [limits](design.md#hosts) justify keeping a direct run available.
- **Decided (Ebbe and Rowan, 2027-01-02):** finish upgrades first and stop at the first host failure. A control plane may already be down. An omitted upgrade must still allow replacement of a lost node.
- **Rejected:** inferring permanent loss from no answer. Only a person can authorize forgetting the state of a silent host.

### Availability before disruption

- **Decided (Ebbe and Rowan, 2027-01-02):** [one check](design.md#before-a-node-or-host-goes-down) for a node or all affected nodes on a host. Checking one at a time misses their combined loss. Always refusing downtime would rule out maintenance on small control planes.
- **Decided (the maintainer, 2027-01-02):** no drain by default. When requested, drain before installation so a blocked eviction can stop the upgrade before the next boot changes.

### Read node changes once

- **Decided (Ebbe and Bram, 2027-01-02):** share [one set of node changes](design.md#one-set-of-node-changes) across strategies and the dry run. It must also describe a new host before OpenTofu can plan.
- **Decided (Ebbe, Bram and the Talos builder, 2027-01-02):** move node changes, protected machine configuration and the view of changed paths to iteration 6. Hosts is their first reader.
- **Why:** Talos reads the image, intent and health from nodes and takes order and role from topology. Only the planned schematic comes from OpenTofu, even with no changes.
- **Rejected:** a fourth reader of resource addresses for hosts. `Machines()`, `Lines()` with its private `vms`, and `DeletedVolumes()` already interpret them separately.

### Machine configuration in memory

- **Decided (the maintainer, 2027-01-02):** keep both complete configurations in memory to tell what changed. The [type hides its value](design.md#machine-configuration) even in an error. The plan and trace show only changed paths.
- **Rejected:** asking the node with `talosctl apply-config --dry-run` to predict restarts. In Talos 1.15.0, `auto` always reports “without a reboot” and the diff can contain secrets.

### OpenTofu's plan waits for a host that is not set up

- **Decided (the maintainer, 2027-01-01):** the preview lists the VMs from topology and OpenTofu state, and the plan is made after the hosts' step and applied without a second question. It stops where it deletes a volume that the list did not name.
- **Rejected:** comparing the whole plan with the list, and asking again.
- **Rejected:** a sync that asks for `host configure` first, which is a step of this one.

### Bootstrapping a cluster is part of a sync

- **Decided (the maintainer, 2026-12-31):** `cluster sync` has a sub-plan for the bootstrap.
- **Why:** with the hosts, the DNS and the machines in the plan, it is the last part of making a cluster outside it.
- **Proposed (the line lead, 2026-12-31):** `cluster bootstrap` stays as a command on the same steps.

### Commit and push together

- **Decided (the maintainer, 2027-01-02):** show each direct push to `main` and cover it with the one yes. Leave both operations to the operator on another branch. Flux follows only `main`.
- **Rejected:** pausing for a person between steps or guessing who can bypass protection. With Git 2.98 and a local refusing hook, `git push --dry-run` succeeded. Only the push found the refusal.
- **Decided (Ebbe and Bram, 2027-01-02):** [one step per file list](design.md#commit-and-push), before hosts in the iteration order. A held push must leave no commit. The next early push would carry it and Flux could apply files for absent nodes.
- **Decided (Ebbe and Bram, 2027-01-02):** fetch before the question on every branch. Only commit and push depend on the branch. Stop a checkout missing remote commits only when it needs to push. A remote-only change or an unrelated local commit is no reason to push. If the remote is silent, leave both operations to the operator.
- **Rejected:** plain `git pull --rebase` refuses an uncommitted topology edit. Use `--autostash` with it.
- **Decided (Ebbe and Bram, 2027-01-02):** omit the sign-in wait if the hash is missing or unconfirmed and this run will not push it. Omit a new cluster's Flux start if its files are missing from `main` and this run will not push them. Neither omission changes the exit code.
- **Rejected:** parsing Git's messages to distinguish refusals. Fetch checks whether the remote answers and whether it is ahead.
- **Decided (the maintainer, 2027-01-02):** `host install` must commit on any branch before erasing. A local commit preserves the new passphrase even if delivery fails. The old one needs no protection because the operator named its host for erasure.

### Which telemetry files go first

- **Decided (the maintainer, 2027-01-02):** push what a writer needs and wait until it works. The example pairs the tenant with its hash. A new cluster can push both with its files because its own Flux has yet to start.
- **Decided (the line lead, 2027-01-02):** for a running cluster [push the hash alone first](design.md#telemetry). The [gateway policy](../../../kubernetes/apps/lgtm/ingest/securitypolicy.yaml) sets `X-Scope-OrgID` from the authenticated username. That suffices to accept and store telemetry without losing the first batches.
- **Rejected:** adding the tenant first. In Forgejo fixture copies, `autark8s check` rejected a new or first-signal tenant without `telemetry.signals` (`cluster-files`). Adding the declaration requires the writer credential and both controller kustomizations, which start Alloy. The hosts already have a tenant and their list change passed.
- **Decided (Ebbe, 2027-01-02, after review):** once the [sign-in wait](design.md#telemetry) starts, retry every unsuccessful attempt until the deadline. A single lost connection could otherwise start a writer before the gateway accepts it.
- **Cost (Iris, 2027-01-02):** after the second push the writer's Flux can apply it before the ingest's, just as with a single push. For a few minutes Grafana lacks the tenant, [Alertmanager refuses alerts until its config loads](../../observability/observability.md) and rules send them again at the next evaluation. A new retention period takes effect late without loss.

### Talos images on running nodes

- **Decided (the maintainer, 2027-01-02):** only [`cluster sync`](design.md#talos-in-cluster-sync) upgrades running Talos images. One plan orders restarts and Kubernetes upgrades. OpenTofu still gives new nodes the declared image.
- **Rejected:** one worker first. [Omni upgrades control planes first](https://docs.siderolabs.com/omni/cluster-management/upgrading-clusters). Workers renew Talos certificates through them, so running workers ahead is less tested. [One worker setting needs all control planes on 1.15](https://docs.siderolabs.com/talos/v1.15/configure-your-talos-cluster/lifecycle-management/upgrading-talos). A panic costs a control plane and, with only one, the API until someone selects the old slot at the console.
- **Decided (the maintainer, 2027-01-02):** ship the strategy and handover in one release. Ignoring image changes alone would break [the current procedure](../../../docs/procedures/upgrade-talos.md) before sync can replace it.
- **Decided (Ebbe, 2027-01-02):** keep `image` and ignore its changes. [Live runs](../cluster-versions/findings.md#a-talos-upgrade-with-talosctl-outside-opentofu) show running nodes stay put and a recreated worker gets the declared version and extensions. Dropping the attribute lacks that proof.
- **At the next Talos provider upgrade**, check whether a lost node repair can apply the new configuration contract to nodes still running the older minor.
- **Decided (the maintainer, 2027-01-02):** allow downgrades only within a minor. The default etcd stayed within 3.6 across [Talos 1.13.0–14](https://github.com/siderolabs/talos/blob/v1.13.14/pkg/machinery/constants/constants.go#L428) and 3.7 across [1.14.0–9](https://github.com/siderolabs/talos/blob/v1.14.9/pkg/machinery/constants/constants.go#L443). [1.15.0](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/constants/constants.go#L445) has no second patch to compare. Revisit if a patch changes the etcd minor.
- **Decided (the maintainer, 2027-01-02):** when the file names an allowed image that conflicts with the marked target, reinstall the file's image even if it is running. Our [BIOS VMs use GRUB](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/runtime/v1alpha1/bootloader/bootloader.go#L83-L90). The running image cannot tell us [which image the installer selected for the next boot](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/runtime/v1alpha1/bootloader/grub/install.go#L301-L305).

### The core and the new dry run come before Talos

- **Decided (the maintainer, 2026-12-31):** iterations 1 to 3 come before the Talos strategy.
- **Why:** the branches of a Talos upgrade need a dry run that can show them.
- **Cost:** v0.3 waits for the Talos strategy, and so for these.

### A timeline of facts, and states where behaviour differs

- **Decided (the maintainer, 2026-12-31):** a run keeps its facts as a timeline of snapshots. A snapshot shares its unchanged parts with the one before it.
- **Proposed (the line lead, 2026-12-31):** the phases of a machine are a list with one function. A sketch of the Talos upgrade written both ways planned the same steps, and six phases needed only two kinds of step.
- **Reopen the state pattern** when machines, phases and kinds of step grow, such as with probing servers and running playbooks.
- **Rejected:** states of the store, which is data and behaves the same whatever it holds, and an object for each state of a step, which would share with the middleware the job of driving it.

## Markers

### Annotations on the nodes, and no state of sync's own

- **Decided (the maintainer, 2026-12-31):** an annotation on a node records intent, which is who changes it and towards which version, and never progress. One package sets, reads and clears it. The first one is the target version of a Talos upgrade.
- **Why:** sync can read what a node runs, but not who cordoned it or why it runs another version than the file's.
- **Rejected:**
  - A marker for how far an upgrade got. The nodes' versions say it, and a marker can be out of date.
  - A node label set through Talos. It is part of the machine config, which OpenTofu manages, so sync would see its own marker as a change. [Our labels](../../labelling-convention.md) are also only for what something selects on.
