# Design

Status: approved 2026-12-29

The outcome is in [#1915](https://github.com/a-h-i/autark8s/issues/1915). In a user namespace, root in a pod is an ordinary user on the node. What was run and read is in [findings.md](findings.md).

## What changes

| Where                                          | Change                                                                                                                                                                                           |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `tofu/modules/talos-config`                    | Two documents on every worker of a cluster that has a `runners` pool: `user.max_user_namespaces`, and a containerd handler `user-namespaces`, which is Talos's default one with writable cgroups |
| `kubernetes/configs/actions-runner-controller` | The RuntimeClass `user-namespaces`                                                                                                                                                               |
| `kubernetes/apps/arc-runners/scale-set`        | `hostUsers: false` and the RuntimeClass. `dind` gets all capabilities, `procMount: Unmasked` and no seccomp profile in place of `privileged`. A fourth init container, privileged, runs `true`   |
| `kubernetes/apps/buildkit`                     | `hostUsers: false`                                                                                                                                                                               |
| Pages                                          | [The pages](#the-pages) and the release note                                                                                                                                                     |

- **The fourth init container** is there because containerd makes a pod's `/sys` writable only when one of its containers is privileged, and `docker run --privileged` in a job needs that. `setup-buildx-action` starts such a container. It is in the pod's user namespace too, and ends before the runner starts.
- **`autark8s update` gets no step.** No starter file changes.

## The update

`autark8s update` moves only files. Flux moves the pods once the branch is merged, and the nodes move at `autark8s cluster sync`. New pods don't start on a node that isn't synced, and the old pods should run on one that is, which the proof shows. **So a cluster with CI is synced from the update branch, before the merge.** The release note says so, and nothing else holds the pods back.

### What the note says

Under Breaking, for each cluster that runs the CI runners or BuildKit:

1. Finish a Kubernetes upgrade that is open. `cluster sync` can refuse the plan until then.
2. On the update branch, with the new tools installed (`mise install`):

   ```sh
   autark8s cluster sync <cluster>
   git add kubernetes/ talos/ tofu/
   git commit -m "chore: sync <cluster>"
   ```

   Sync shows its plan and asks. No node reboots. With nothing to commit, go on.

3. Merge the branch. Until then nobody syncs that cluster from `main`: that takes the setting off the nodes again. Whoever gives the update up after the sync does exactly that.
4. BuildKit restarts once at the merge, so a build that runs at that moment fails.

The other clusters are synced after the merge, as always.

**For who merged first,** the note and the troubleshooting page say:

- New jobs wait at GitHub, which cancels a job after 24 hours in the queue. Jobs that already have a runner go on, but fail when they need BuildKit, which is down.
- The pods in `arc-runners` don't get to `Running`, and `kubectl -n arc-runners describe pod <pod>` names `user-namespaces`.
- `autark8s cluster sync <cluster>` from `main` is all it takes. The pods then start by themselves.

**For a cluster with no pool called `runners`,** a sync puts nothing on the nodes, so it doesn't help. Whoever runs BuildKit or the runners there adds [the way back](#adopters-patches) on the update branch, before the merge.

### Does the rest of v0.3 allow a sync before the merge?

Yes, as read in the code of v0.2.0 to `main` ([findings](findings.md#read-in-the-source)): nothing else in v0.3 needs the merge first. The release that ships this looks again at what landed since.

## Adopters' patches

The starters patch by position: `volumes/0` and `initContainers/2` of a scale set, `containers/0` and `volumeClaimTemplates/0` of BuildKit. **The new init container goes last, so every position stays.** Rendered with the reference and the fixture project, the only differences are the lines of this change.

| An adopter's own patch                                                                         | After the update                                                                           |
| ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| changes, adds or inserts by position, as the starters do                                       | means the same                                                                             |
| sends the runners to another pool of the cluster                                               | works when the cluster also has a pool called `runners`: every worker then has the setting |
| sets `dind`'s `securityContext` or `privileged`, or replaces the whole list of init containers | still builds, and `dind` doesn't work. The note says what to take out or copy              |
| uses `hostPID` or `hostIPC` in the pod                                                         | still builds, and Kubernetes refuses the pod. The note says so                             |

The last two can't be told from the files with certainty, and we know of nobody who does either, so they get a line in the note and no check.

**The way back,** for a job that can't run in a user namespace, is a patch on the capability page: `hostUsers: true`, no `runtimeClassName`, and `dind`'s `securityContext` back to `privileged: true`. It builds. For BuildKit it is `hostUsers: true` alone.

## Talos upgrades

- **What it costs:** the handler repeats four lines of Talos's default, since containerd's handlers don't inherit. They are the same in v1.14.4 and v1.15.0. When Talos changes them, ours has to follow.
- **What notices:** a test that reads the default handler from the Talos image, `/etc/cri/conf.d/00-base.part`, and fails when ours differs in anything but the writable cgroups. The image's version is in Renovate's Talos group, so the test runs on the pull request that bumps it.
- **What it can't notice:** an adopter who sets a Talos version the platform has not been tested with.

What touches the plan for cluster versions ([#1401](https://github.com/a-h-i/autark8s/issues/1401)), to be settled between the two leads:

- **The first sync on v0.3 changes the machine config of every worker of a CI cluster.** While those nodes are a Kubernetes minor behind the file, `cluster sync` refuses that plan. So the order is upgrade, sync, merge. Its iteration 12 upgrades first; its iteration 13 covers a lost node.
- **That sync restarts containerd on all those workers at once.** A Talos upgrade takes one node at a time.
- **Kubernetes v1.33 is the oldest that works** without feature gates. A warning about supported versions could know this.

## The pages

- **`docs/runbooks/update-a-project.md`, section 3,** says to sync after the merge. It needs:
  - the step before the merge: read the notes, and where one says so, sync that cluster from the update branch and commit what sync wrote;
  - in the table, for the OpenTofu modules: at `autark8s cluster sync <cluster>`, after the merge unless the notes say before;
  - that nobody syncs the cluster from `main` between that sync and the merge, and that a sync from `main` undoes it when the update is given up.
- **`docs/troubleshooting/ci-jobs-slow-or-queued.md`:** what who merged first sees, and the sync.
- **`docs/capabilities/ci-runners.md`:** the user namespace, the pool's name as a condition, the limit on IDs and the way back.
- **`design/ci.md`:** how it works and why. In §4 the bullet "The cost of the example's choice" goes. What replaces it is about the user namespace only: root in a build step is an ordinary user on the node.

## The proof

On barn, with one kept `tests/e2e/run volumes` cluster whose worker pool is called `runners` in the run's copy:

1. **The update, both ways round,** from the old manifests and the old modules:
   - **Merge first:** Flux gets the new manifests. A job that waits, one that runs, and one that needs BuildKit show what each does, and the pods' events give the note its words. Then `cluster sync` alone, and the waiting job runs.
   - **Sync first:** the cluster goes back to the old form, and a job runs on it. Then `cluster sync` with a job running, a job on the old pods, the new manifests, and a job on the new pods. BuildKit still has its cache.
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

**If the GitHub App can't be had in time,** BuildKit alone is the part to ship: one line and one kernel setting, with no handler, RuntimeClass or extra init container.

## Decided

By the maintainer, 2026-12-29:

- **A release note only, for a Flux that is ahead of the nodes.** Turned down: a Job in `infra-configs` that finishes only on a synced node, so that Flux holds the apps until then. It would keep CI running for who merges first, at the price of a part that every CI cluster carries for one update. Also turned down: a switch that `cluster sync` writes into the cluster's files, and the node setting in a v0.2 release first.
- **Every worker of a cluster with a `runners` pool gets the setting.** Turned down: every worker of every cluster, which turns off one of Talos's hardening defaults where nothing is gained.
- **No promise for kind or QEMU.** Both are tried, and the note says what happened.
- **The note is under Breaking.**
- **The RuntimeClass and the handler are called `user-namespaces`.** An adopter's patch may carry the name.
- **The test repository and the GitHub App** are asked for when the build needs them.

## Left to the builder

The value of `user.max_user_namespaces`, where the test of the handler lives, and the words of the pages.
