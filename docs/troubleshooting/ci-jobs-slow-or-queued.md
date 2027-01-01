# CI jobs are slow or queued

A job on `autark8s-ci-lite` or `autark8s-ci-heavy` waits long before it starts, or runs much longer than usual. A job waits at GitHub when its scale set is at its maximum, waits in ARC while its runner pod and volume start, or runs slowly on a loaded node. Run `eval "$(autark8s cluster kubeconfig ci)"` first.

## Healthy

The CI runners dashboard (`dashboards/ci/runners.json`), over the time the job ran:

- **Busy runners** stays under each scale set's maximum. At the maximum, new jobs wait at GitHub, and nothing here measures how long.
- **Time to a runner** is under about 20 seconds at p95: each scale set keeps one idle runner, which takes a job at once (with the starter default `minRunners: 1`; bursts include pod and volume startup).
- **Run time per job and node:** a job takes about as long on each runner node.
- **Runner node CPU** stays under the node's vCPUs.

In the cluster:

```sh
kubectl -n arc-runners get ephemeralrunners
kubectl -n arc-runners get pods -o wide
kubectl -n arc-runners get pvc
```

- Every EphemeralRunner is `Running` or about to be; none is `Failed`.
- Each runner pod is `Running` on a node of the `runners` pool (`autark8s.org/pool: runners`, such as `ci-runners`), with its volume `Bound`.

## Causes seen

- **The nodes don't have the user namespace settings.** New runner pods and `buildkitd-0` don't start. `kubectl -n arc-runners describe pod <pod>` says `RuntimeClass handler "user-namespaces" does not support user namespaces`. `kubectl -n buildkit describe pod buildkitd-0` says `failed to start noop process for unshare: fork/exec /proc/self/exe: no space left on device`, though no disk is full. First look for `user_namespaces: true` in `topology/clusters/ci.yaml`, on the node pool the runners use: add it when it is missing, as after an update merged without it or a setup that skipped it ([CI runners](../capabilities/ci-runners.md#user-namespaces)). Then run `autark8s cluster sync ci` from the branch Flux follows, and commit the field and anything sync wrote. The pods start by themselves, and the waiting jobs run. GitHub cancels a job after 24 hours in the queue.
- **The maximum was reached.** Several pushes in one minute kept a job queued at GitHub. Busy runners sits at the maximum while it lasts. The way out is a higher `maxRunners` in `kubernetes/ci/apps/arc-runners/lite` or `heavy`, which needs the memory for the extra pods on the runner nodes ([Runner sets](../capabilities/ci-runners.md#runner-sets) covers sizing sets together; the reference patch silences `PodNotScheduled` for `arc-runners`).
- **A host's drives were saturated.** Runners on a host whose HDD mirror carried heavy random writes waited on its drives: jobs ran slowly though the nodes' CPUs were idle. The Host disk IO dashboard shows which VM loads the drives; [host-drives-slow.md](host-drives-slow.md) says what to do.
- **One node ran heavy jobs much slower.** Many heavy jobs sharing one node's vCPUs ran several times slower than on a node with fewer. The run time table shows it per node, and Runner node CPU sits at the node's vCPUs. A heavy pod's CPU request in `kubernetes/ci/apps/arc-runners/heavy/kustomization.yaml` caps how many fit on a node; check its pod-level `spec.resources` (not container resources): `kubectl -n arc-runners get pod <pod> -o jsonpath='{.spec.resources}{"\n"}'`.

## Likely causes

None of these has been confirmed yet; move one up to "Causes seen" when it is.

- **A `Failed` EphemeralRunner keeps its slot,** so the scale set runs one runner fewer than its jobs. `kubectl -n arc-runners get ephemeralrunners` shows it.
- **A runner pod OOM-killed early stays `Running`,** and queued jobs wait behind it. Its pod shows a restart or an OOM kill in `kubectl -n arc-runners describe pod <pod>`.
- **A runner pod waits for its volume:** Time to a runner rises, and the pod's claim is `Pending`. The node's data disk may be full.
