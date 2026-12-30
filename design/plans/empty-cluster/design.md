# Design

Status: draft

What is wanted is in [the outline](outline.md), why each choice was made in [the decisions](decisions.md), and what waits for the maintainer in [the questions](questions.md).

## Goals

- An adopter takes a cluster down by editing its file and running `cluster sync`, and sees every volume that goes before saying yes.
- An emptied cluster disturbs nothing else: `check` passes and every other cluster's and host's commands work.
- A typo never empties a cluster.
- A runbook leads from a running cluster to nothing left, in the project and outside it.

## What empty is

```yaml
name: ci
id: 2
# requirements, talos_version, kubernetes_version, extensions, api_hostname: as before
hosts: [xeon-w2145] # then []
node_pools: {}
```

- **All nine required fields stay required.** `hosts` may be `[]` and `node_pools` may be `{}`; neither may be left out.
- **`node_pools: {}` is what takes the VMs down.** `hosts: []` follows, once they are gone ([question 1](questions.md#1-emptying-hosts-alone-cant-tear-down-the-vms-is-an-order-of-two-edits-right)).
- **The cluster keeps its name and ID** until its file is removed.

## What each reader does with an empty cluster

| Reader                                                                                 | On an empty cluster                                                                                                       | Changed in |
| -------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- | ---------- |
| `cluster sync`                                                                         | Applies: deletes the DNS records, writes the files, destroys the VMs. Doesn't ask the cluster for its versions or volumes | 1          |
| `cluster sync` with `hosts: []` while the state holds VMs                              | Refuses in OpenTofu's words, `Provider instance not present`, before anything changes                                     | none       |
| `cluster sync` of a cluster whose root has its own `dns.tf`                            | Refuses a plan that deletes those records, as today: they go first, by hand                                               | none       |
| `cluster sync --check`, `--files-only`, `check` cluster-files                          | Applies: the files of a cluster with no nodes                                                                             | 1          |
| `observability set`, `unset`                                                           | Applies: works for the whole project                                                                                      | 1          |
| OpenTofu modules, `cluster tofu`                                                       | Apply: no VMs, and no `talos_cluster`                                                                                     | 1          |
| `check` topology-schema                                                                | Passes, with a line that the cluster has no VMs                                                                           | 2          |
| Inventory, so every `host` playbook                                                    | Applies: a listed host keeps the bridge and has no API proxy for it; with `hosts: []`, neither                            | 2          |
| `hetzner vswitch sync`                                                                 | Applies: wants no server for it, and detaches those no other cluster lists                                                | 2          |
| `host remove`                                                                          | Reads it, for any host (2), and may leave a cluster empty (3)                                                             | 2, 3       |
| `cluster signal add`, `remove`                                                         | Apply: they edit the file                                                                                                 | 2          |
| `cluster patch add`                                                                    | Works for all nodes or a role; refuses a pool or node the file doesn't have, as today                                     | 2          |
| `cluster component add`                                                                | Applies, without today's warning; `infra:openbao` refuses, as it needs a data disk                                        | 2          |
| `cluster bootstrap`, `kubeconfig`, `talosconfig`, `upgrade`, `prove public-reply`      | Refuse: `the cluster ci has no control plane node`                                                                        | 2          |
| `cluster kubeconfig --oidc`, `runtime-folder`, `signal list`, `vswitch cluster`        | Work: they use nothing that is empty                                                                                      | none       |
| `check` host-capacity, requirement-data, cilium-cluster, lb-pools, certificate-issuers | Pass, with nothing to count                                                                                               | none       |
| `host capacity`, completion, `secret new`, `update`                                    | Work: they count or offer nothing for it                                                                                  | none       |
| `cluster add`                                                                          | Still makes a cluster with at least one host, and doesn't reuse the empty one's ID                                        | none       |

A cluster with workers and no control plane is not empty: sync and OpenTofu refuse it as today.

## The teardown

`cluster sync <cluster>` on `node_pools: {}`, with the hosts still listed:

1. It shows the DNS records it deletes, the files it changes and OpenTofu's plan, then every volume that goes, and one line that this takes the whole cluster down, in place of today's warnings about etcd's quorum. Then it asks.
2. On a yes it deletes the records, writes the files and applies the plan. Each VM is shut down, its volumes in a volume group are overwritten, and then all of it is deleted. A large disk takes [as long as writing it once](../../../tofu/modules/talos-vm/README.md#a-volume-is-overwritten-before-it-is-deleted).
3. If it fails halfway, the same command goes on. From another workstation it may [ask for a volume to be deleted by hand](../../../tofu/modules/talos-vm/README.md#a-volume-is-overwritten-before-it-is-deleted).

**Older parts are safe.** A new CLI on a project whose modules are from an earlier release gets that module's refusal, and an older CLI refuses before OpenTofu runs.

## What is left once it is empty

In the order of the runbook:

| What                                                                                                             | Removed by                                                                                                                             |
| ---------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Records of its apps in DNS                                                                                       | Removing the apps while the cluster still runs: external-dns deletes a record only while it runs                                       |
| Bridges and API proxy on the hosts                                                                               | `host configure` on each, after `hosts: []`                                                                                            |
| Its place on a vSwitch, and the servers there                                                                    | `vswitch cluster remove`, then `hetzner vswitch sync`                                                                                  |
| **Outside autark8s,** the state object and its old versions                                                      | At the bucket's provider, while the project still has the bucket's credentials. The state is encrypted and holds the cluster's CA keys |
| Its files: `topology/clusters/<cluster>.yaml` and the folders under `kubernetes/`, `talos/` and `tofu/clusters/` | `git rm -r`                                                                                                                            |
| Its age recipient and rule                                                                                       | Taking `clusters.<cluster>` out of `autark8s.yaml`, then `secret sync`                                                                 |
| Its tenant, its password at the ingest, its Slack key and its alert rules                                        | [Remove a tenant](../../../docs/runbooks/add-an-observability-tenant.md#remove-a-tenant), which needs the files gone                   |
| **Outside autark8s,** the infra zone and its delegation, the writer's grants and principal                       | At the DNS provider                                                                                                                    |
| **Outside autark8s,** the deploy key `flux-<cluster>`                                                            | On the Git host. Git history keeps the encrypted private half                                                                          |
| **Outside autark8s,** OIDC clients made for its apps                                                             | At the identity provider                                                                                                               |
| **Outside autark8s,** the apps' own buckets, such as a Postgres backup's, and their credentials                  | At the provider, if the adopter doesn't keep the data                                                                                  |

## Iterations

Each is one pull request, and `main` is safe after each: the file becomes valid only in iteration 2, after the readers that skip the schema are ready for it. Iteration 1 needs nothing. **1 and 2 ship in the same release:** after 1 alone, `check` and every host playbook refuse the file that takes a cluster down. Iterations 2 and 3 wait for #2032, which has `vswitch_sync.go` and `host remove` open.

### 1. `cluster sync` takes a cluster down

- **Outcome:** an adopter sets `node_pools: {}`, syncs, and the cluster's VMs, volumes, networks and DNS records are gone.
- **Holds:** the modules accept `node_pools: {}`, and only that; sync, its DNS and its version check do the same. `check` and the host playbooks still refuse the file, as they do today.
- **Shown by:** a new stage of `tests/e2e/run` on the dev platform: the small cluster is emptied and synced, no domain, volume or network of it is left on a host, a second sync says `nothing changed`, then `hosts: []` and a sync that says it again. Unit tests hold the rule of what is empty, and `tofu test` holds the modules.
- **Watch:** a misspelt, missing or null `node_pools`, or a misspelt `nodes`, must be refused by sync and by `cluster tofu`: each needs its own test, seen failing. `talos_cluster` gets `lifecycle { enabled }`, not a `count`: its address stays, and the plan of a running cluster must show no change ([finding](findings.md#opentofu)).

### 2. An emptied cluster's file is valid

- **Outcome:** a project with an emptied cluster passes `check`, and its other clusters and hosts work as before.
- **Holds:** the two minimums leave the schema; `check`'s line; `hetzner vswitch sync` without its refusal of empty hosts, if #2032 has not removed it; [the topology page](../../../docs/project/topology.md).
- **Shown by:** unit tests of the inventory and the vSwitch plan with an emptied cluster beside a full one, and `mise run host-vm`: a host whose only cluster is emptied loses its bridge and its API proxy, and a second run changes nothing.
- **Watch:** a vSwitch whose clusters are all empty wants no server. Its preview must name every server it would remove.

### 3. `host remove` may leave a cluster empty

- **Outcome:** an adopter whose only server is gone for good gets it out of the project, with the cluster that was on it.
- **Holds:** the refusal of #2032 goes. The command says which cluster it leaves without VMs before it asks, and that `cluster sync` then clears what is left of it. [The runbook](../../../docs/runbooks/remove-a-host-that-is-gone-for-good.md) loses its line on that refusal, and its step 4, which sends a cluster with no control plane to a recovery page, gets the case of an emptied one.
- **Shown by:** the existing tests of `host remove` against a real OpenTofu: the last host dropped, then a plan of the emptied cluster that needs no libvirt provider.
- **Watch:** `host remove` takes the host out of the state first, so `hosts: []` is right here at once, unlike in a teardown.

### 4. The runbook: removing a cluster

- **Outcome:** an adopter removes a cluster for good with nothing left behind. Closes #932.
- **Holds:** `docs/runbooks/remove-a-cluster.md` and its row in the runbooks' list. It backs up or moves the data, removes the apps, tears the cluster down, and then goes through the table above in that order. It stops a reader whose cluster is the project's ingest, or has a `dns.tf` of its own.
- **Shown by:** written from a real run on the dev platform, on a cluster with an app, a data disk and a tenant, as [the guide](../../../docs/contributing/runbook-writing-guide.md) asks. The run ends with a search of the project for the cluster's name that finds nothing. Hetzner's vSwitch and a public DNS provider are not in that run, and the page says so where they come up.
- **Watch:** the project's files go only after the last sync of the cluster and after its state object, which need them. What the run leaves behind answers [question 3](questions.md#3-a-runbook-or-a-cluster-remove-command).

## What adopters see

| Iteration | Release note                                                                                                                                                  |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1         | Added: `cluster sync` takes down a cluster whose file has `node_pools: {}`. It deletes its volumes; before, it refused. Needs the modules of the same release |
| 2         | Changed: a cluster file may have `hosts: []` and `node_pools: {}`. `hetzner vswitch sync` then removes servers no cluster lists, where it refused             |
| 3         | The unreleased note of `host remove` is corrected: the refusal never ships if this lands before the release, else Changed                                     |
| 4         | None of its own: the page is linked from the note of iteration 1                                                                                              |

None is breaking: each allows what was refused, and no file has to change.

## Calls made without the maintainer

1. A pool still needs a node, unlike the lead's reading that all three minimums go ([why](decisions.md#a-node-pool-still-has-at-least-one-node)).
2. An emptied cluster with `telemetry.signals` stays a tenant until its files are gone, so its last telemetry can still be read.
3. The cluster that is the project's ingest is out of scope: the ingest has to move first, and no page covers that.

## Left to the builder

- Where sync learns that a file states an empty `node_pools`.
- The words of each message. A line after `check`'s results has a precedent in `report.RetentionNotes`.
- The new stage's name, and whether it extends an existing one.
