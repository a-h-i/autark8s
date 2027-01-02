# CI runners

Run your GitHub Actions jobs on your own cluster instead of on GitHub's hosted runners, in runner sets you size for your jobs. A workflow names a set in `runs-on`.

**Built from:**

- [Actions Runner Controller](https://github.com/actions/actions-runner-controller) (ARC), GitHub's operator for self-hosted runners. It starts a runner pod for each job.
- [Zot](https://zotregistry.dev), an OCI registry, here a pull-through cache. It keeps the runners' image pulls off the public registries' limits.
- [BuildKit](https://github.com/moby/buildkit), the engine behind `docker build`. It builds images with a cache that every job shares.

**Use it when:**

- jobs are long or heavy, and hosted runners' minutes cost more than a node of your own;
- jobs need to reach what only your network reaches;
- builds pull the same images and layers again and again, and a warm cache saves the time.

**Skip it when:**

- hosted runners are fast and cheap enough for your jobs: self-hosted runners are one more thing to keep running;
- the repositories are public: GitHub advises against self-hosted runners there, because a pull request from anyone runs its code on them.

**You need:**

- a GitHub organisation or repository, and the right to register a GitHub App on it (step 2);
- a Docker Hub account, for a read-only access token (step 3);
- a cluster that shares no vSwitch with one you need to protect, since jobs run code nobody reviewed ([why](../../design/networking/firewalls.md#5-clusters-that-share-a-vswitch));
- a node pool named `runners`, with [`user_namespaces: true`](#user-namespaces), and a services node (sizes in step 1).

## How it works

- **A runner set** is one size of runner, with a name a workflow puts in `runs-on`. ARC keeps between its least and its most runners, and starts one pod per job.
- **Two sets to start from:** `autark8s-ci-lite`, 4 GiB, for jobs that only build or check, and `autark8s-ci-heavy`, 10 GiB, for test suites and other heavy jobs. They are starter files: resize them, rename them, remove one, or add sets of your own ([Runner sets](#runner-sets)).
- **Every set** registers with the same organisation or repository, and runs on the nodes of the `runners` pool (`autark8s.org/pool: runners`, [Topology](../project/topology.md#node_poolspool)).
- **Root in a job is an ordinary user on the node.** The runner pods and BuildKit run in [user namespaces](#user-namespaces).

## 1. Add the parts to the cluster

```sh
autark8s cluster component add <cluster> infra:actions-runner-controller --apply
autark8s cluster component add <cluster> app:arc-runners --apply
autark8s cluster component add <cluster> app:zot --apply
autark8s cluster component add <cluster> app:buildkit --apply
```

Each app gets a folder of starter files under `kubernetes/<cluster>/apps/`. They are yours to change. The starters are sized for a services node with 16 GiB and a 200 GiB data disk, and a runners node with 48 GiB, 16 vCPUs and a 300 GiB data disk.

| File, under `kubernetes/<cluster>/apps/`      | Change                                                                               |
| --------------------------------------------- | ------------------------------------------------------------------------------------ |
| `arc-runners/scale-set-patch.yaml`            | `githubConfigUrl`: your organisation (`https://github.com/<org>`), or one repository |
| `arc-runners/{lite,heavy}/kustomization.yaml` | One runner set each: its name, how many runners, and their memory, CPU and disk      |
| `zot/registries-patch.yaml`                   | The registries the cache serves                                                      |
| `zot/helmrelease-patch.yaml`                  | The cache's volume size                                                              |
| `buildkit/kustomization.yaml`                 | The cache's volume size and the memory request and limit                             |

In `topology/clusters/<cluster>.yaml`, set `user_namespaces: true` on the `runners` pool, and run `autark8s cluster sync <cluster>`. Without it no runner and no BuildKit starts ([User namespaces](#user-namespaces)).

**Its telemetry** is kept as long as any other cluster's. Runners write many logs that nobody reads after a few weeks, so you may state [shorter periods](../project/topology.md#telemetryretention-how-long-a-clusters-signals-are-kept) for this cluster, with `autark8s observability retention set <cluster> metrics=14d logs=14d`.

### Runner sets

Each set is a folder under `kubernetes/<cluster>/apps/arc-runners/`, listed under `resources` in that folder's `kustomization.yaml`. In the set's own `kustomization.yaml`:

| Value                      | What it sets                                              |
| -------------------------- | --------------------------------------------------------- |
| `nameSuffix`               | The suffix of the set's objects, unique to the set        |
| `runnerScaleSetName`       | Workflow `runs-on` name                                   |
| `minRunners`, `maxRunners` | How many runners wait idle, and the most that run at once |
| the volume's `storage`     | Each runner's work disk                                   |
| `resources`                | Each runner's memory and CPU                              |

- **Add a set:** copy `lite/` to a folder of its own, change its `nameSuffix`, its `runnerScaleSetName` and its sizes, and list the folder under `resources`.
- **Remove a set:** take its folder out of `resources`, and delete it.
- **Size them together:** the sets share the `runners` pool's memory. Each set's `maxRunners` times its memory, added up, must fit in what the pool's nodes have for pods, or jobs wait for room.

## 2. Register a GitHub App

ARC registers runners as a GitHub App. Confirm the permissions in ARC's own documentation ("Authenticating to the GitHub API") for the version you run:

1. In the organisation's settings, Developer settings, GitHub Apps, create an App. Repository permissions: Actions read-only, Administration read and write, Metadata read-only. Organization permissions: Self-hosted runners read and write. No webhook is needed.
2. Generate a private key (a `.pem` file) and install the App on the organisation, for the repositories that use the runners. The App ID is on the App's page; the installation ID is the number at the end of the installation's URL.
3. Write the Secret:

   ```sh
   autark8s secret new --k8s-secret arc-runners/arc-github-app kubernetes/<cluster>/apps/arc-runners/arc-github-app.sops.yaml github_app_id github_app_installation_id github_app_private_key
   ```

   Fill in the three values with the `sops edit` command it prints.

## 3. Give Zot a Docker Hub token

Zot signs in to Docker Hub, so anonymous pull limits do not stop the runners. Create a read-only access token in Docker Hub, then:

```sh
autark8s secret new --k8s-secret zot/zot-sync-credentials kubernetes/<cluster>/apps/zot/zot-sync-credentials.sops.yaml credentials.json
```

The value of `credentials.json` is `{"index.docker.io": {"username": "<user>", "password": "<token>"}}`. ghcr.io needs no credential.

## 4. Push and check

Commit and push. Once the cluster's `apps` layer is Ready, the two runner sets show under your organisation's Actions settings, Runners. [CI jobs are slow or queued](../troubleshooting/ci-jobs-slow-or-queued.md) says what to check when jobs wait.

## User namespaces

Every user ID in a runner pod or in BuildKit is another, unprivileged one on the node. `container:` jobs, service containers, `docker compose`, `docker/setup-buildx-action`, image builds and `docker run --privileged` work in it.

The nodes need two Talos settings for this. The pool the runners use asks for them, in `topology/clusters/<cluster>.yaml`:

```yaml
node_pools:
  runners:
    role: worker
    taints: [{ key: autark8s.org/pool, value: runners, effect: NoSchedule }]
    user_namespaces: true
    nodes:
      # as they are
```

`autark8s cluster sync <cluster>` then brings, with no reboot:

- the containerd handler `user-namespaces`, to the workers of that pool;
- `user.max_user_namespaces`, to every worker of the cluster, as BuildKit can run on any of them.

**Runners on another pool,** or on more than one: set the field on each pool they use. The pool's name doesn't matter to it. **A cluster with BuildKit and no runners** takes it on any worker pool.

**An image with a user or a file whose ID is above 65535 fails,** as each pod has 65536 IDs. A build step that gives a file such an ID says `Invalid argument`. A pull says `failed to Lchown`, with a hint about `/etc/subuid` that doesn't apply here. Rebuild the image with lower IDs, or take what runs it, the runner set or BuildKit, out of the user namespace, as below.

**A job that can't run in a user namespace** (including one that needs `hostPID`, `hostIPC`, `hostNetwork`, or `volumeDevices`) needs its runner set back in the node's; for those fields, add this patch and then set the field in the set's pod template. Add this to the set's own `kustomization.yaml`, under `patches`:

```yaml
- target:
    kind: HelmRelease
  patch: |-
    - op: replace
      path: /spec/values/template/spec/hostUsers
      value: true
    - op: remove
      path: /spec/values/template/spec/runtimeClassName
    # The test fails the build if the base's third init container stops being dind.
    - op: test
      path: /spec/values/template/spec/initContainers/2/name
      value: dind
    - op: replace
      path: /spec/values/template/spec/initContainers/2/securityContext
      value:
        privileged: true
```

Leave the init container `writable-sys` as it is. The other sets stay as they are. For BuildKit, add this under `patches` in `buildkit/kustomization.yaml`:

```yaml
- target:
    kind: StatefulSet
    name: buildkitd
  patch: |-
    - op: replace
      path: /spec/template/spec/hostUsers
      value: true
```
