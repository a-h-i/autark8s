# CI

A suggested shape for running GitHub Actions jobs on your own hardware, with the `ci` example cluster as the worked case. The example runs [Actions Runner Controller](https://github.com/actions/actions-runner-controller) (ARC) for the runners, a shared [BuildKit](https://github.com/moby/buildkit) for image builds and [Zot](https://zotregistry.dev/) as a pull-through registry cache. Each decision says what the example does, why, and what it costs. The troubleshooting page is [ci-jobs-slow-or-queued.md](../docs/troubleshooting/ci-jobs-slow-or-queued.md), and the dashboard is [dashboards/ci/runners.json](../dashboards/ci/runners.json).

## 1. Goals and rules

- **A job fails only because the code is wrong.** Nobody re-runs a job to get a green check. Every choice below serves it: a fresh runner per job, a build service that stays up, a cache of its own, and limits that make a job wait instead of dying.
- **Fast is the second goal.** Local NVMe, a warm BuildKit and a local image cache save most of what a job spends on pulling and building.
- **A limit, stated plainly.** A cluster on one host is down when its host is down. The caches live on local volumes ([topolvm.md](storage/topolvm.md)), so a rebuilt cluster starts with empty ones and refills them over the next runs. The example accepts this; a second host with a second runner node narrows it.

| Rule                                                                                                  | Enforced by                                                                                                                                                                   |
| ----------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Every pod is in default deny, so each flow below needs its own allow                                  | Cilium ([network-policies.md](networking/network-policies.md#1-the-rules))                                                                                                    |
| Runner pods reach the internet on 80 and 443, and in the cluster BuildKit on 1234 and Zot on 5000     | `examples/reference/kubernetes/ci/apps/arc-runners/arc-runners-egress.yaml`                                                                                                   |
| Only runner pods reach BuildKit                                                                       | `examples/reference/kubernetes/ci/apps/buildkit/networkpolicy.yaml`                                                                                                           |
| Only runner pods and BuildKit reach Zot                                                               | `examples/reference/kubernetes/ci/apps/zot/networkpolicy.yaml`                                                                                                                |
| Zot takes pushes only under `ci/`                                                                     | Zot's access control: read-only for every path in `kubernetes/apps/zot/helmrelease.yaml`, writable for `ci/**` in `examples/reference/kubernetes/ci/apps/zot/push-patch.yaml` |
| The controller and the listeners reach the internet only at GitHub, by name on 443                    | `kubernetes/controllers/actions-runner-controller/arc-egress-to-github.yaml`                                                                                                  |
| Runner pods can't reach the API server; root on their node can ([§6](#6-reaching-the-outside))        | The `arc-runners` namespace lacks `autark8s.org/api-server-access` ([network-policies.md](networking/network-policies.md#1-the-rules))                                        |
| Nothing from outside the cluster reaches a runner, BuildKit or Zot                                    | `deny-world-ingress`: none of them carries `autark8s.org/world-ingress` ([network-policies.md](networking/network-policies.md#1-the-rules))                                   |
| A scale set's patch fails the build when the base's first volume stops being the runner's data volume | The `test` operations in `examples/reference/kubernetes/ci/apps/arc-runners/lite/kustomization.yaml` and `heavy/kustomization.yaml`, run by the `kustomize` check             |

## 2. The cluster

- **Keep the services and the runners on different nodes.** A job can fill a disk, get evicted, exhaust memory or reboot its node. The things every job depends on, such as the registry and BuildKit, should not share that fate.
  - The example has `ci-services` for the long-lived pieces (the runner controller, Zot, BuildKit) and `ci-runners` for the throwaway runner pods (`examples/reference/topology/clusters/ci.yaml`).
  - **The runners' pool is tainted** (`autark8s.org/pool=runners:NoSchedule`). Runner pods select the pool and tolerate the taint (`kubernetes/apps/arc-runners/scale-set/helmrelease.yaml`); everything else stays off it.
  - The cost: a node more to size and to pay for. CPU isn't reserved by the split, since both nodes' vCPUs float over the host's shared cores; memory is.
- **No public ingress.** The controller and the runners connect out to GitHub; nothing connects in. `ci` lists no Gateway.
- **One control plane,** since the cluster has one host: three control planes on one host would fail together.
- **Size from what the services hold.** `ci-services` has a 200 GiB data disk, which holds BuildKit's 110 GiB cache and Zot's 40 GiB cache, and 16 GiB of memory. `ci-runners` has 16 vCPUs, 48 GiB of memory and a 300 GiB data disk for the runners' volumes.
- **If your hardware differs between hosts,** a second runner node on a host with other drives works with the storage classes as they are: heavy runners take `any-disk` ([storage-classes.md](storage/storage-classes.md#3-any-disk)), which fits whichever disk the node has.

## 3. Runners

### The suggested shape

- **An ephemeral runner per job.** Each job gets a fresh runner pod, deleted when the job ends, so no file, process or credential leaks to the next job. A job also can't wedge a long-lived runner for the jobs after it. The example is ARC's runner scale sets: `kubernetes/apps/arc-runners/` and the controller in `kubernetes/controllers/actions-runner-controller/`.
  - The cost: every job pays to start a pod and its volume, which an idle runner hides ([Idle runners](#idle-runners-and-the-maximum)).
- **A Docker daemon beside the runner,** for jobs that use `container:`, mount the workspace into it or run `docker compose`. We suggest ARC's Docker-in-Docker mode, the one that gives a job a Docker daemon: a `dind` container runs `dockerd` beside the runner, so each runner pod has its own daemon, deleted with it. ARC's other mode, Kubernetes mode, starts each of a job's containers as a pod of its own ([ARC's documentation](https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#using-docker-in-docker-or-kubernetes-mode-for-containers)).
  - The cost: the runner pod has all capabilities and a privileged container, so its namespace is labelled Pod Security `privileged` (`kubernetes/apps/arc-runners/namespace.yaml`). Nothing else may share that namespace. The network rules in [§1](#1-goals-and-rules) contain the pod, not the node, so plan for a job that breaks out of its user namespace to root there ([§6](#6-reaching-the-outside)).
- **Two sizes, each its own scale set.** Most jobs need little memory; a few need a lot. One size for all means either a big reservation for every job or OOM kills for the big ones. A job picks with `runs-on`:
  - `autark8s-ci-lite`, for jobs that only build or check: 4 GiB, a 10 GiB volume.
  - `autark8s-ci-heavy`, for test suites and anything that runs many containers: 10 GiB and 3.5 CPUs requested, a 13 GiB volume.

  Both are in `examples/reference/kubernetes/ci/apps/arc-runners/` (`lite/`, `heavy/`).

- **Authenticate ARC with a GitHub App,** through a key of its own, so it can be revoked without touching other runners. The example reads it from `arc-github-app.sops.yaml` and points the scale sets at an organisation in `scale-set-patch.yaml`.
- **Take ARC's CRDs from the chart** (`crds: CreateReplace` in the controller's HelmRelease), so they stay in step with its version. When a chart version changes them, follow ARC's upgrade procedure, which the HelmRelease's header links.

### A customised pod

The example copies the chart's Docker-in-Docker pod into its own `template`, with `containerMode` unset, because the chart's own `dind` layout can't be changed. What it changes, and why:

- **dockerd runs at the pod's MTU.** At the default 1500, a job's network drops packets on the overlay. The `dind` container reads `eth0`'s MTU and passes it to dockerd for its bridges and every network a job creates.
- **The pod runs in a user namespace:** root in a job is an ordinary user on the node ([below](#a-user-namespace)).
- **dockerd puts job containers under the pod's cgroup** (`--cgroup-parent`), inside the pod's memory limit and in its metrics. In its own cgroup namespace that is Docker's default. It matters where a cluster makes `dind` privileged again: it then shares the node's cgroup namespace, and Docker's default parent would sit at the node's root.
- **One memory limit for the whole pod,** under `template.spec.resources`. The containers set none of their own, so a job's memory can sit in the runner or in `dind` and either may use all of it. A limit on each container would reserve it twice.
- **The `dind` and init images are pinned by tag and digest.** A node keeps its old copy of a tag the registry has rebuilt; a new digest makes the next runner pull it.
- **Docker Compose in the runner.** An init container copies the plugin from the `dind` image, since the runner's image ships without it.
- **dockerd pulls through Zot** ([§5](#5-the-image-cache)): a `hosts.toml` per upstream, mounted from a ConfigMap (`examples/reference/kubernetes/ci/apps/arc-runners/registry-mirrors-patch.yaml`).

### A user namespace

The runner pods and BuildKit run with `hostUsers: false`, so every user ID in the pod is another, unprivileged one on the node. What makes that work:

- **The nodes allow it.** Talos sets `user.max_user_namespaces` to 0. When a pool of the cluster has `user_namespaces: true` in the topology, the machine config of every worker raises it (`tofu/modules/talos-config/patches/worker.yaml.tftpl`), as BuildKit can run on any of them. Other clusters keep Talos's default.
- **`dind` can write its cgroup.** Kubernetes gives an unprivileged container a read-only one, and `dockerd` makes a cgroup per job container. The machine config of the workers in the pool with `user_namespaces: true` adds a containerd handler, `user-namespaces`, which is Talos's default one with writable cgroups. The RuntimeClass of that name is in `kubernetes/configs/actions-runner-controller/`. BuildKit doesn't need it.
- **`dind` isn't `privileged`.** It has all capabilities, `procMount: Unmasked` and no seccomp profile. All of them count only inside the pod's user namespace.
- **One init container is `privileged`, and only runs `true`.** containerd makes a pod's `/sys` writable when one of its containers is privileged, and `docker run --privileged` in a job needs that; `docker/setup-buildx-action` starts such a container. It is in the user namespace too, and ends before the runner starts. It is the last init container, so a cluster's patches by position keep their meaning.

**The cost:**

- **An image with an ID above 65535 fails,** as Kubernetes gives each pod 65536 of them. [The capability page](../docs/capabilities/ci-runners.md#user-namespaces) has the ways out.
- **The handler repeats Talos's default one,** as a containerd handler doesn't inherit. The `talos-validate` check compares the two on the Talos image the repository pins, so a Talos release that changes its default fails the pull request that brings it.
- **A pod does not start on a node without the setting.** The nodes get it at `autark8s cluster sync`, once the topology asks for it, so a cluster that gets these parts by an update gets the field and a sync first.
- **Kubernetes refuses host namespaces and raw block volumes.** A pod with `hostUsers: false` cannot set `hostPID`, `hostIPC`, `hostNetwork` (unless the alpha gate `UserNamespacesHostNetworkSupport` is enabled), or `volumeDevices` ([talos.md](research/talos.md#user-namespaces)).

**Choices:**

- **No setting turns it off:** the way back is a patch on the capability page.
- **A field on the pool turns the settings on** (`node_pools.<pool>.user_namespaces`, [topology.md](../docs/project/topology.md#node_poolspool)), and the module holds them. Only the runner pods use the handler, so only their pool carries it. The runner sets still pick their nodes by the label `autark8s.org/pool: runners`, which a cluster can patch.
  - The cost: an updated cluster adds the field by hand.
  - Rejected: going by the pool's name, `runners`, because it changes nodes without the file saying so.
  - Rejected: patch files in the project (`talos/<cluster>/patches/pools/`). Every project would hold a copy of the handler that goes stale when Talos changes its default.
  - Rejected: every worker of every cluster, which turns off one of Talos's hardening defaults where nothing is gained.
- **Only the release note says to add the field and sync first.** Rejected: a Job in `infra-configs` that ends only on a synced node, so that Flux holds the apps until then. Every CI cluster would carry it for one update.
- **No promise for kind or QEMU.** kind works in a job; `docker/setup-qemu-action` can't, as Talos's kernel has no `binfmt_misc` ([talos.md](research/talos.md#user-namespaces)).

### A volume per job

- **Give each runner pod a volume of its own** for Docker's data and the workspace: a TopoLVM volume created with the pod and deleted with it (`volumes[0]`, an ephemeral claim). The example mounts it at `/var/lib/docker` and `/home/runner/_work`.
  - **A job that fills it fails** with no space left, and the other runners keep theirs. On a disk shared by every pod, one job's data starves the rest.
  - In the chart's own layout Docker's data isn't a pod volume, so nothing caps it per pod; whether the kubelet counts it for eviction is unclear. A volume of its own makes the cap explicit.
  - The cost: a pod waits for a volume when the data disk is full, and each start creates and formats a volume.
- **Size the volume from what jobs use.** The example takes 10 GiB for lite and 13 GiB for heavy. We suggest measuring the peak used per pod over a working period (`kubelet_volume_stats_used_bytes`), adding headroom, and raising it when a job outgrows it: the size is one line in the scale set's folder.
- **Heavy takes the `any-disk` class,** lite the cluster's default. With one drive type per node the two come out the same; on nodes with different drives, heavy runners still find a volume.
- **The volumes' total fits the disk.** At the maximum the example asks for 5 × 10 + 2 × 13 = 76 GiB of the runner node's 300 GiB, and TopoLVM keeps 10 GiB of a volume group free ([topolvm.md](storage/topolvm.md#5-facts)).

### Idle runners and the maximum

- **Keep one idle runner per scale set** (`minRunners: 1`), so the next job starts at once. Without it a job waits for a pod and its volume to start. An idle runner counts toward the maximum and costs a volume.
  - The target is the idle count plus the jobs running, up to the maximum.
  - More idle runners help when a burst of jobs from one push should not wait: set the count to the burst's size. The example keeps one.
- **Set the maximum from the node, not from demand** (`maxRunners`: 5 lite, 2 heavy). Requests equal limits for memory, so 5 × 4 + 2 × 10 = 40 GiB of the runner node's 48 GiB is spoken for, and a job beyond the maximum waits in GitHub's queue instead of being OOM-killed. A queued job is slow; an OOM-killed job is red.
  - Requests below limits let the node run out of memory.
  - **CPU is a request on heavy and no limit anywhere,** so a job on an idle node may use all of it. The request caps how many heavy pods fit, and the trade-off is yours: too many heavy jobs on few vCPUs each run several times slower, so a queue can beat sharing. Watch the node's CPU on the dashboard rather than a pod's, since the containers a job starts may fall outside what the pod reports.
- **A maximum that lets pods outnumber room** leaves runner pods `Pending`. That is slow, not red, and a reason to keep runner pods out of the pod-not-scheduled alert ([§7](#7-monitoring)).

## 4. BuildKit

- **One long-lived buildkitd, shared by every job.** Layers, cache mounts and the Dockerfile frontend's images survive between runs, and every workflow and branch shares them. The alternative, a BuildKit per job with a remote cache, starts cold and pushes and pulls its cache every time. The example is `kubernetes/apps/buildkit/`, with a cache volume of 110 GiB in `examples/reference/kubernetes/ci/apps/buildkit/kustomization.yaml`.
  - **Why not a Docker build in each runner's own daemon:** it starts with an empty cache, and the pod's volume dies with the job.
  - **The cost:** one more service every job depends on, and a cache that all branches share. A PR's build can write cache entries that a release build later reads. If that matters for you, give release builds a BuildKit of their own.
- **It runs privileged in a user namespace** ([§3](#a-user-namespace)), so root in a build step is an ordinary user on the node. Its namespace is labelled Pod Security `privileged`.
  - **Rootless BuildKit is the safer variant,** and the one BuildKit's own examples recommend against container breakout: it runs as an ordinary user. It still needs seccomp and AppArmor set to `Unconfined` ([BuildKit's rootless example](https://github.com/moby/buildkit/blob/master/examples/kubernetes/pod.rootless.yaml)), which the stricter Pod Security levels refuse, so its namespace is relaxed either way.
- **Jobs connect with buildx's `remote` driver over plain TCP.** A network policy admits only the runner namespace. Every job could read a client certificate, so mTLS would add no barrier.
- **Builds reach the internet on 80 and 443, and Zot.** `RUN` steps share buildkitd's network, which is open for the same reason as the runners' ([§6](#6-reaching-the-outside); `buildkit-egress.yaml`, [network-policies.md](networking/network-policies.md#4-what-pods-may-reach-outside)).
- **Garbage collection is built in,** from `examples/reference/kubernetes/ci/apps/buildkit/buildkitd.toml`, with two policies: drop everything unused for two weeks, and stay under 80% of the volume. One policy can't do both: with a space limit set, collection stops once usage is under it. The cache has a PVC of its own, so a wrong setting can fill only that.
- **TCP probes, and a liveness probe that waits about five minutes** (30 seconds apart, ten failures). A restart kills every running build, so a slow answer under load must not cause one. `buildctl debug workers`, which BuildKit's examples use as a probe, can take longer than a probe allows when the disk is busy.
- **Memory: 4 GiB requested, 6 GiB at most,** on a node of 16 GiB. The request keeps BuildKit off the front of the eviction queue; the limit keeps a burst of builds from starving Zot, Flux and the ARC listeners, which share the node. Size yours from what BuildKit holds when idle and under load.
- **The mirror settings are in the overlay's `buildkitd.toml`,** not in the base: BuildKit reads one file, and which mirror it pulls through is the cluster's.
- **Sharing an image between jobs of one run:** the first job builds it on the shared BuildKit and pushes it to Zot under `ci/`; later jobs pull it, which is cheaper than building it again. A job that needs the images in its own Docker daemon bakes them with `--load` instead.

## 5. The image cache

- **A pull-through cache beats pulling from the registries every time.** Jobs and builds pull the same base images over and over; a cache near the runners makes that fast and keeps it going when a registry rate-limits or is slow. The example is Zot, which proxies several registries from one binary, each under its own path. The base says how Zot runs (`kubernetes/apps/zot/`); the cluster's folder says which registries it syncs from, `/docker.io` and `/ghcr.io` in the example (`registries-patch.yaml`).
  - The runners' Docker daemons and BuildKit use it as their mirror, and fall back to the upstream registry when it can't serve.
  - **Zot pulls from Docker Hub with an account,** because Docker Hub limits anonymous pulls per address, and an empty cache, after a first sync or a rebuild, needs the most. The credentials are a SOPS file, `zot-sync-credentials.sops.yaml`.
- **Pushes only under `ci/`, with no login.** The mirror paths take no pushes, so a job can't replace a cached upstream image. Under `ci/`, anyone who reaches Zot may push and overwrite. A login would add no barrier, since every job would hold it, and the images there are only CI's own, never a release.
  - A network policy alone can't stop a runner from pushing; the access control in Zot's config does.
- **Zot reaches only its upstreams,** by name on 443: every host under `docker.io` and `ghcr.io`, and the blob hosts those registries redirect to (`zot-egress.yaml`, beside the list in the cluster's folder). A new upstream is an entry in the list and its hosts in the policy.
- **Retention:**
  - Under `ci/`, a tag is kept for 72 hours after its push.
  - Elsewhere, tags and untagged blobs not pulled for two weeks are deleted. An image that comes back into use is pulled from upstream again.
  - Zot's garbage collector then frees the layers, daily after a one-hour delay.
- **Plain HTTP, inside the cluster only.** Docker pulls Zot's own address through a `hosts.toml` for it, like the mirrors'.
- **Why not another registry:** Harbor is a larger system for what a cache needs, and one `registry:2` instance proxies one upstream.

## 6. Reaching the outside

- **By name where the set is fixed,** open where it isn't. The controller and the listeners reach GitHub's API, `github.com` and the Actions service, `*.actions.githubusercontent.com`, by name. Runner pods and BuildKit reach the internet on 80 and 443 with no list: jobs from any repository pull from mirrors and CDNs that change, so a list would break with every new Dockerfile. This is [the repo's rule for open-ended callers](networking/network-policies.md#4-what-pods-may-reach-outside).
- **What that leaves open.** A job can send what it reads to anywhere on the internet. Jobs run code nobody reviewed in the cluster's own network, and the policies in [§1](#1-goals-and-rules) are what keep its pods from reaching anything but BuildKit and Zot.
- **What a job reaches if it becomes root on its node.** The policies bind pods, not the node's own network. Root there holds what the node holds: the tokens of the pods on it, with what each may do at the API server, and the Secrets those pods use. Alloy runs on every node, and its token reads no Secret or ConfigMap (`kubernetes/controllers/alloy/helmrelease-node.yaml`). Give no pod on that node a grant to read Secrets across the cluster.

## 7. Monitoring

- **The cluster reports like every other** ([observability.md](observability/observability.md#6-what-runs-in-a-cluster)), to its own tenant, `ci`.
- **ARC's metrics are scraped** from the controller and the listeners every minute, by a `PodMonitor` that the `ci` configs layer lists (`kubernetes/configs/actions-runner-controller/podmonitor.yaml`): runners pending and running, jobs assigned and running, and how long they wait and run.
- **Each job's start and end come from its runner's log.** A Loki rule (`kubernetes/apps/arc-runners/job-times.yaml`) records them per pod, with the pod's node, as `ci:runner_job_started_timestamp_seconds` and `ci:runner_job_completed_timestamp_seconds`. The dashboard subtracts them for run time per node, which shows a node that is slower than the rest.
- **Keep only a few series of a runner pod.** Each job runs in a new pod, so each of its other per-pod series is a new series every job and counts against the tenant's series limit. The example's Alloy keeps CPU and memory from cAdvisor, and a pod's info, creation and start times, phase and resource requests from kube-state-metrics, and drops the rest of the `arc-runners` namespace (`examples/reference/kubernetes/ci/controllers/alloy-metrics-drop/metrics-drop.alloy`).
- **Three platform alerts change for runners** (`examples/reference/kubernetes/ci/configs/platform-monitoring/`, [alerting.md](observability/alerting.md#2-where-alerts-are-defined)):
  - `PodNotScheduled` and `VolumeFillingUp` leave out the `arc-runners` namespace. A runner pod can wait for room or a volume without being broken, and a job that fills its volume fails on its own.
  - `AlloyLogsStopped` also needs the silent writer (`component_id`) to be retrying. The runners' node sends no log line between jobs, so silence alone isn't a fault.
- **The dashboard** shows busy and waiting runners, time to a runner, run time per node and job, and the runner node's CPU. [The troubleshooting page](../docs/troubleshooting/ci-jobs-slow-or-queued.md) says how to read it.

## 8. How jobs use it

| What      | Value in the example                                                          |
| --------- | ----------------------------------------------------------------------------- |
| `runs-on` | `autark8s-ci-lite` or `autark8s-ci-heavy`                                     |
| BuildKit  | `tcp://buildkitd.buildkit.svc.cluster.local:1234`, with no client certificate |
| Zot       | `zot.zot.svc.cluster.local:5000`, with no login; pushes only under `ci/`      |

- **Cap a test runner's parallelism** to what a heavy pod's memory holds. A tool that sizes its workers from the node's CPU count sees all of the node's vCPUs, not the pod's share.
- **Cancel a superseded run and filter by path.** A new push cancels the PR's previous run, and a check runs only when the files it builds from change. Both leave runners free for the jobs that matter.
- **Keep a way back to hosted runners.** If a repository chooses its runner through a variable, such as a repository variable read by `runs-on`, you can move checks to GitHub's runners while the cluster is down.
