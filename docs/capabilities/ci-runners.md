# CI runners

Run your GitHub Actions jobs on your own cluster instead of on GitHub's hosted runners. A workflow picks a size in `runs-on`: `autark8s-ci-lite` or `autark8s-ci-heavy`.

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
- room for the runners: the starters assume a runners node with 48 GiB and 16 vCPUs (step 1).

## 1. Add the parts to the cluster

```sh
autark8s add component <cluster> infra:actions-runner-controller
autark8s add component <cluster> app:arc-runners
autark8s add component <cluster> app:zot
autark8s add component <cluster> app:buildkit
```

Each app gets a folder of starter files under `kubernetes/<cluster>/apps/`. They are yours to change. The starters are sized for a services node with 16 GiB and a 200 GiB data disk, and a runners node with 48 GiB, 16 vCPUs and a 300 GiB data disk.

| File, under `kubernetes/<cluster>/apps/`      | Change                                                                               |
| --------------------------------------------- | ------------------------------------------------------------------------------------ |
| `arc-runners/scale-set-patch.yaml`            | `githubConfigUrl`: your organisation (`https://github.com/<org>`), or one repository |
| `arc-runners/{lite,heavy}/kustomization.yaml` | How many runners, and their memory and CPU, for your nodes                           |
| `zot/registries-patch.yaml`                   | The registries the cache serves                                                      |
| `zot/helmrelease-patch.yaml`                  | The cache's volume size                                                              |
| `buildkit/kustomization.yaml`                 | The cache's volume size and the memory limit                                         |

## 2. Register a GitHub App

ARC registers runners as a GitHub App. Confirm the permissions in ARC's own documentation ("Authenticating to the GitHub API") for the version you run:

1. In the organisation's settings, Developer settings, GitHub Apps, create an App. Repository permissions: Actions read-only, Administration read and write, Metadata read-only. Organization permissions: Self-hosted runners read and write. No webhook is needed.
2. Generate a private key (a `.pem` file) and install the App on the organisation, for the repositories that use the runners. The App ID is on the App's page; the installation ID is the number at the end of the installation's URL.
3. Write the Secret:

   ```sh
   autark8s-secret-skeleton --secret arc-runners/arc-github-app kubernetes/<cluster>/apps/arc-runners/arc-github-app.sops.yaml github_app_id github_app_installation_id github_app_private_key
   ```

   Fill in the three values with the `sops edit` command it prints.

## 3. Give Zot a Docker Hub token

Zot signs in to Docker Hub, so anonymous pull limits do not stop the runners. Create a read-only access token in Docker Hub, then:

```sh
autark8s-secret-skeleton --secret zot/zot-sync-credentials kubernetes/<cluster>/apps/zot/zot-sync-credentials.sops.yaml credentials.json
```

The value of `credentials.json` is `{"index.docker.io": {"username": "<user>", "password": "<token>"}}`. ghcr.io needs no credential.

## 4. Push and check

Commit and push. Once the cluster's `apps` layer is Ready, the two runner sets show under your organisation's Actions settings, Runners. [CI jobs are slow or queued](../troubleshooting/ci-jobs-slow-or-queued.md) says what to check when jobs wait.
