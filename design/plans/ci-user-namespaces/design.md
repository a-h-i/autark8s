# Design

Status: draft

The outcome is in [#1915](https://github.com/a-h-i/autark8s/issues/1915). In a user namespace, root in a pod is an ordinary user on the node. What was run and read is in [findings.md](findings.md).

## What changes

| Where                                          | Change                                                                                                                                                                                           |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `tofu/modules/talos-config`                    | Two documents on every worker of a cluster that has a `runners` pool: `user.max_user_namespaces`, and a containerd handler `user-namespaces`, which is Talos's default one with writable cgroups |
| `kubernetes/configs/actions-runner-controller` | The RuntimeClass `user-namespaces`, and the Job `needs-cluster-sync` ([the update](#the-update))                                                                                                 |
| `kubernetes/apps/arc-runners/scale-set`        | `hostUsers: false` and the RuntimeClass. `dind` gets all capabilities, `procMount: Unmasked` and no seccomp profile in place of `privileged`. A fourth init container, privileged, runs `true`   |
| `kubernetes/apps/buildkit`                     | `hostUsers: false`                                                                                                                                                                               |
| Pages                                          | `design/ci.md`, `docs/capabilities/ci-runners.md`, the troubleshooting page and the release note                                                                                                 |

- **The fourth init container** is there because containerd makes a pod's `/sys` writable only when one of its containers is privileged, and `docker run --privileged` in a job needs that. `setup-buildx-action` starts such a container. It is in the pod's user namespace too, and ends before the runner starts.
- **`autark8s update` gets no step.** No starter file changes.

## The update

`autark8s update` moves only files. Flux moves the pods once the branch is merged, and the nodes move at `autark8s cluster sync`, which [the runbook](../../../docs/runbooks/update-a-project.md#3-merging-and-what-moves-when) puts after the merge. So by the documented order the pods change first. With nothing done about it, new runner pods and BuildKit would not start until the sync: jobs wait at GitHub, and only the pods' events say why.

**The pick: Flux holds the apps until the nodes are ready.** The Job `needs-cluster-sync` runs `true` on a node of the `runners` pool, in a user namespace and with the RuntimeClass, so it can only finish on a node that has the setting. It is in the `infra-configs` layer, which waits for what it applies, and the `apps` layer depends on that one.

```mermaid
flowchart TD
  merge["The update branch is merged"] --> configs["infra-configs applies the Job needs-cluster-sync"]
  configs --> ready{"Does the runners' node have the setting?"}
  ready -- "no" --> hold["apps is not applied: the old runners and BuildKit go on. infra-configs is not ready and names the Job"]
  hold --> sync["autark8s cluster sync"]
  sync --> ready
  ready -- "yes" --> apps["apps applies: new runner pods, and BuildKit restarts once"]
```

- **The adopter does what they do today:** merge, then sync. Syncing from the update branch before the merge works too, and then nothing is held.
- **How they are told:** the release note, the Job's name in `flux get kustomizations`, and the alert `FluxResourceNotReady` after 30 minutes. The troubleshooting page has the Job's name.
- **What it costs:** until the sync, no change to any app of that cluster is applied. The Job checks one runners' node. When a sync fails on another node, sync itself says so.
- **A new cluster** has the setting from its first boot, so the Job finishes at once.
- **Not run yet.** That Flux holds the layer is read in its source, not tried, so it is the first thing the build tries. If it doesn't hold, the fallback is the note alone, with the sync before the merge, and the maintainer is asked again.

Turned down:

- **The release note alone:** no code, but whoever merges first has no CI until they sync.
- **A switch that `cluster sync` writes into the cluster's files:** `autark8s check` fails until those files are written, and `--files-only` writes them without touching a node. The switch would be merged together with the pods.
- **The node setting in a v0.2 release first:** v0.2 stays as it is, and `update` can't see whether the nodes were synced.

## Adopters' patches

The starters patch by position: `volumes/0` and `initContainers/2` of a scale set, `containers/0` and `volumeClaimTemplates/0` of BuildKit. **The new init container goes last, so every position stays.** Rendered with the reference and the fixture project, the only differences are the lines of this change.

| An adopter's own patch                                                                         | After the update                                                              |
| ---------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| changes, adds or inserts by position, as the starters do                                       | means the same                                                                |
| sends the runners to another pool of the cluster                                               | works: every worker of the cluster has the setting                            |
| sets `dind`'s `securityContext` or `privileged`, or replaces the whole list of init containers | still builds, and `dind` doesn't work. The note says what to take out or copy |
| uses `hostPID` or `hostIPC` in the pod                                                         | still builds, and Kubernetes refuses the pod. The note says so                |

The last two can't be told from the files with certainty, and we know of nobody who does either, so they get a line in the note and no check.

**The way back,** for a job that can't run in a user namespace, is a patch on the capability page: `hostUsers: true`, no `runtimeClassName`, and `dind`'s `securityContext` back to `privileged: true`. It builds.

## Talos upgrades

- **What it costs:** the handler repeats four lines of Talos's default, since containerd's handlers don't inherit. They are the same in v1.14.4 and v1.15.0. When Talos changes them, ours has to follow.
- **What notices:** a test that reads the default handler from the Talos image, `/etc/cri/conf.d/00-base.part`, and fails when ours differs in anything but the writable cgroups. The image's version is in Renovate's Talos group, so the test runs on the pull request that bumps it.
- **What it can't notice:** an adopter who sets a Talos version the platform has not been tested with.

What touches the plan for cluster versions ([#1401](https://github.com/a-h-i/autark8s/issues/1401)), to be settled between the two leads:

- **The first sync on v0.3 changes the machine config of every worker of a CI cluster.** While those nodes are a Kubernetes minor behind the file, `cluster sync` refuses that plan, so the apps stay held until the upgrade. Its iteration 12 upgrades first; its iteration 13 covers a lost node.
- **That sync restarts containerd on all those workers at once.** A Talos upgrade takes one node at a time.
- **The Job doesn't run again after a Talos upgrade.** The upgrade command could check the handler on the node it just upgraded.
- **Kubernetes v1.33 is the oldest that works** without feature gates. A warning about supported versions could know this.

## The proof

On barn, with one kept `tests/e2e/run volumes` cluster whose worker pool is called `runners` in the run's copy:

1. **The update:** the cluster runs the old manifests and takes a job. Flux gets the new ones: the apps are held, and a second job still runs. Then `cluster sync`, with a job running: the hold ends, BuildKit restarts with its cache, and the next job runs in the new pod.
2. **Real GitHub jobs through ARC,** before and after: `container:`, a service container, `docker compose`, `setup-buildx-action`, an image build on the shared BuildKit, and `docker run --privileged`.
3. **kind and `setup-qemu-action`,** once each before and after, to say what happens.

What it needs from the maintainer:

- **A private repository for the test,** and leave for the session to push a workflow to it.
- **A GitHub App installed on that repository alone,** with the repository permissions of [the page](../../../docs/capabilities/ci-runners.md#2-register-a-github-app). The maintainer makes it, writes its key into the run's copy with the command the session gives, and deletes the App afterwards. The run's own age key is throwaway and can open that file, so the App must reach nothing else.
- **A slot on barn.**

Zot and its Docker Hub token are left out: Docker falls back to the registries.

## What is cut

- **A setting to turn it off.** The way back is a patch.
- **A larger ID range per pod.** An image with IDs above 65535 is a known limit, and the page names the kubelet setting that raises it.
- **A new stage of `tests/e2e/run`.** It would need the GitHub App on every run.

**A smaller first version is BuildKit alone:** one line and one kernel setting, with no handler, RuntimeClass, extra init container or GitHub App. It would try the hold first. It is not the pick, because both parts ship in v0.3 and need the same sync. If the App can't be had in time, it is the part to ship.

## Decisions for the maintainer

1. **What happens when Flux is ahead of the nodes?** Pick: Flux holds the apps. The alternative is the note alone, which is simpler and stops CI for whoever merges first.
2. **Which nodes get the setting?** Pick: every worker of a cluster with a `runners` pool, the name the page already asks for. The alternative is every worker of every cluster. That needs no rule, but turns off one of Talos's hardening defaults on clusters that gain nothing from it.
3. **Do we promise kind or QEMU?** Pick: neither. No page promises them today. The note says what the proof showed.
4. **Is the note under Breaking?** Pick: yes. Some images stop working, and the apps wait for a sync.
5. **The names** `user-namespaces`, for the RuntimeClass and the handler, and `needs-cluster-sync`. An adopter's patch may carry the first.
6. **The proof's repository, App and slot,** as above.

## Left to the builder

The Job's image, the value of `user.max_user_namespaces`, where the test of the handler lives, and the words of the pages.
