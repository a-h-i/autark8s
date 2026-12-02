# BuildKit

Facts about buildkitd v0.35.0 on Kubernetes, its buildx remote driver, garbage collection and registry mirrors, gathered on 2026-11-09.

## Releases

- **BuildKit:** v0.35.0, marked "Latest" on GitHub, published 2026-11-11 (checked 2026-11-16). The other facts on this page were gathered on v0.34.2, and the v0.35.0 release notes change none of them. V: https://github.com/moby/buildkit/releases/tag/v0.35.0
- **Images:** `moby/buildkit:v0.35.0` and `moby/buildkit:v0.35.0-rootless` on Docker Hub. `latest` and `rootless` follow the latest release. V: https://github.com/moby/buildkit/blob/v0.35.0/README.md#containerizing-buildkit
- **Buildx:** v0.38.2, published 2026-11-03. V: https://github.com/docker/buildx/releases/tag/v0.38.2
- **`docker/setup-buildx-action`:** v4.4.1, published 2026-09-16. V: https://github.com/docker/setup-buildx-action/releases/tag/v4.4.1
- **Helm chart:** BuildKit has no official chart. Its README points to plain manifests in `examples/kubernetes`. V: https://github.com/moby/buildkit/blob/v0.34.2/README.md#kubernetes

## Running buildkitd on Kubernetes

- **Manifests:** `examples/kubernetes` has a `Pod`, a `Deployment` with a `Service`, a `StatefulSet` and a `Job`. Each comes in three variants. V: https://github.com/moby/buildkit/blob/v0.34.2/examples/kubernetes/README.md
- **What each kind is for,** in the README's words:
  - `Deployment` + `Service`: "good for random load balancing with registry-side cache".
  - `StatefulSet`: "good for client-side load balancing, without registry-side cache", and useful for consistent-hash mode.
  - V: same page
- **The variants:**
  - `*.privileged.yaml`: "the fully privileged root user". The container sets `privileged: true`.
  - `*.rootless.yaml`: a non-root user, UID 1000. The container sets seccomp `Unconfined`, AppArmor `Unconfined`, `runAsUser: 1000`, `runAsGroup: 1000`, and passes `--oci-worker-no-process-sandbox`.
  - `*.userns.yaml`: `hostUsers: false`, with `privileged: true` (commented "Not really privileged"). It needs user namespaces in the kubelet.
  - The README recommends rootless "to minimize the chance of container breakout attacks".
  - V: same page, and V (code): https://github.com/moby/buildkit/blob/v0.34.2/examples/kubernetes/deployment+service.rootless.yaml, https://github.com/moby/buildkit/blob/v0.34.2/examples/kubernetes/deployment+service.privileged.yaml and https://github.com/moby/buildkit/blob/v0.34.2/examples/kubernetes/deployment+service.userns.yaml
- **The examples' TCP listener:** both Deployment examples listen on `unix://` and `tcp://0.0.0.0:1234`, with mTLS flags (`--tlscacert`, `--tlscert`, `--tlskey`). The README says "Setting up mTLS is highly recommended". V: same pages
- **Probes:** the examples use `buildctl debug workers` as readiness and liveness probe. V (code): same pages
- **Kubernetes' probe defaults:** `timeoutSeconds` 1 and `failureThreshold` 3. V: https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/#configure-probes
- **State directory:**
  - Rootful: `/var/lib/buildkit`, a `VOLUME` in the image.
  - Rootless: `/home/user/.local/share/buildkit`. The rootless examples mount an `emptyDir` there, since the default `VOLUME` fails on some hosts mounted `nosuid,nodev`.
  - V (code): https://github.com/moby/buildkit/blob/v0.34.2/Dockerfile#L225 and https://github.com/moby/buildkit/blob/v0.34.2/Dockerfile#L488-L505
- **Why rootless needs those settings:**
  - Seccomp unconfined: for `unshare` (used by runc) and `mount` (used by snapshotters).
  - AppArmor unconfined: for mounting filesystems. Not needed on hosts without AppArmor.
  - `--oci-worker-no-process-sandbox` replaces Docker's `systempaths=unconfined`, which Kubernetes lacks. The docs call it "discouraged": it can't kill processes left over after a `RUN`, and lets build containers `kill` (and maybe `ptrace`) processes in the daemon's container.
  - V: https://github.com/moby/buildkit/blob/v0.34.2/docs/rootless.md
- **Rootless needs user namespaces:** it runs `rootlesskit buildkitd`. The docs' troubleshooting covers the error when `user.max_user_namespaces` is 0. V: same page, and V (code): https://github.com/moby/buildkit/blob/v0.34.2/Dockerfile#L505
- **Rootless snapshotter:** `overlayfs` needs kernel 5.11 or later; `fuse-overlayfs` is used on 4.18 or later, `native` below that. Network mode is always host. V: https://github.com/moby/buildkit/blob/v0.34.2/docs/rootless.md

## Pod Security and Talos

- **Baseline forbids** `privileged: true`, seccomp set to `Unconfined`, and an AppArmor profile overridden to unconfined. V: https://kubernetes.io/docs/concepts/security/pod-security-standards/
- **User namespaces relax only** `runAsNonRoot`, `runAsUser` and, under baseline, `procMount`. `privileged` and seccomp aren't relaxed. V: https://kubernetes.io/docs/concepts/workloads/pods/user-namespaces/#integration-with-pod-security-admission-checks
- **So each of the three variants** needs a namespace at Pod Security `privileged`. I: from the examples' security contexts and the two pages above.
- **Talos** enforces `baseline` cluster-wide (see [talos.md](talos.md)).
- **Talos disables user namespaces by default:** its KSPP defaults set `user.max_user_namespaces` to `0`, on every mode except containers. V (code): https://github.com/siderolabs/talos/blob/v1.14.5/pkg/kernel/kspp/kspp.go#L105-L108 and https://github.com/siderolabs/talos/blob/v1.14.0/internal/app/machined/pkg/controllers/runtime/kernel_param_defaults.go#L56-L58
- **Enabling them on Talos 1.14:** a `SysctlConfig` document with `user.max_user_namespaces: "11255"`. `UserNamespacesSupport` is on by default in the Kubernetes versions Talos supports. Pods opt in with `hostUsers: false`. V: https://docs.siderolabs.com/kubernetes-guides/security/usernamespace
- **So the rootless and userns variants** don't start on a default Talos node. I: from the two facts above.
- **Talos-specific BuildKit guidance:** **not found** in BuildKit's or Talos's docs.

## Listening on TCP

- **Flag:** `--addr tcp://0.0.0.0:1234`, repeatable, or `[grpc] address = [...]` in `buildkitd.toml`. V: https://github.com/moby/buildkit/blob/v0.34.2/docs/buildkitd.toml.md
- **Plain TCP is supported.** Without TLS config, buildkitd listens in plain text and logs a warning: "TLS is not enabled for %s. enabling mutual TLS authentication is highly recommended". V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/main.go#L786-L799
- **With a CA set,** buildkitd requires and verifies client certificates. V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/main.go#L838-L855
- **Docker's docs:** exposing BuildKit over TCP without TLS is possible but "not recommended. Doing so allows arbitrary access to BuildKit without credentials." V: https://docs.docker.com/build/builders/drivers/remote/

## Buildx's remote driver

- **Create:** `docker buildx create --name remote --driver remote tcp://<host>:1234`. V: https://docs.docker.com/build/builders/drivers/remote/
- **Driver options:** `key`, `cert`, `cacert` (absolute paths), `servername` (defaults to the endpoint's hostname), and `default-load` (default `false`). Any other option is an error. V: same page, and V (code): https://github.com/docker/buildx/blob/v0.38.2/driver/remote/factory.go#L58-L94
- **TLS is off unless a TLS option is given.** V (code): same file, L60-L82
- **No daemon config from the client:** the remote driver rejects a config file (`buildkitd.toml`) and buildkitd flags. The daemon's own config applies. V (code): https://github.com/docker/buildx/blob/v0.38.2/driver/remote/factory.go#L46-L53
- **Features:** OCI and Docker exporters, cache export, multi-platform, direct push. It doesn't load images by default. V (code): https://github.com/docker/buildx/blob/v0.38.2/driver/remote/driver.go#L190-L199
- **Registry logins come from the client:** `buildx build` and `buildx bake` attach a Docker auth provider to the session, which answers BuildKit's credential requests from the client's Docker config. So a shared buildkitd pushes with each job's own `docker login`. V (code): https://github.com/docker/buildx/blob/v0.38.2/commands/build.go#L1078 and https://github.com/docker/buildx/blob/v0.38.2/commands/bake.go#L305
- **In a Kubernetes pod:** Docker's docs say "when executing builds from inside Kubernetes pods, the Buildx builder will need to be recreated from within each pod or copied between them". The docs' example endpoint is `tcp://buildkitd.default.svc:1234`. V: https://docs.docker.com/build/builders/drivers/remote/
- **`docker/setup-buildx-action`:**
  - Inputs `driver: remote` and `endpoint: tcp://<host>:1234`. `driver-opts` takes driver options.
  - For mTLS, the env vars `BUILDER_NODE_<idx>_AUTH_TLS_CACERT`, `_CERT` and `_KEY`.
  - `buildkitd-config` and `buildkitd-config-inline` set a daemon config file, which the remote driver rejects (above).
  - `cleanup` (default `true`) removes the builder at the end of the job.
  - V: https://docs.docker.com/build/ci/github-actions/configure-builder/ and V (code): https://github.com/docker/setup-buildx-action/blob/v4.4.1/action.yml

## Garbage collection

- **Where:** under `[worker.oci]` (or `[worker.containerd]`). The file is `/etc/buildkit/buildkitd.toml` for rootful, `~/.config/buildkit/buildkitd.toml` for rootless, or `--config`. V: https://github.com/moby/buildkit/blob/v0.34.2/docs/buildkitd.toml.md
- **Worker-level keys:**
  - `gc` (bool): turns GC on or off.
  - `reservedSpace`: usage below this is never reclaimed.
  - `maxUsedSpace`: usage above this is reclaimed.
  - `minFreeSpace`: the free disk space GC tries to leave, never going below `reservedSpace`.
  - `gckeepstorage` is deprecated, replaced by `reservedSpace`.
  - V: same page, and V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/config.go#L159-L166
- **`[[worker.oci.gcpolicy]]` fields:** `all` (bool), `filters` (list), `keepDuration`, `reservedSpace`, `maxUsedSpace`, `minFreeSpace`. `keepBytes` is deprecated, replaced by `reservedSpace`. V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/config.go#L245-L269
- **Formats:**
  - `keepDuration`: a Go duration string (`"48h"`, so two weeks is `"336h"`) or an integer number of seconds. Go durations have no day unit. V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/gcpolicy.go#L18-L35
  - Space values: bytes as an integer, a string with a unit (`"512MB"`), or a percentage of the disk (`"10%"`). V: https://github.com/moby/buildkit/blob/v0.34.2/docs/buildkitd.toml.md
  - Units are binary: `"512MB"` is 512 MiB (docker/go-units `RAMInBytes`). V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/gcpolicy.go#L46-L68 and https://github.com/docker/go-units/blob/v0.5.0/size.go#L82-L86
  - A percentage is of the filesystem holding buildkitd's root, rounded up to whole GB. V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/gcpolicy.go#L131-L146
- **Versions:** `reservedSpace`, `maxUsedSpace` and `minFreeSpace` came in v0.17.0 (2024-10-30): "Users can now define storage controls based on how much empty space is available on disk and define reserved and maximum storage limits separately". V: https://github.com/moby/buildkit/releases/tag/v0.17.0 and https://github.com/moby/buildkit/pull/5359
- **Filter record types:** `internal`, `frontend`, `source.local`, `source.git.checkout`, `exec.cachemount`, `regular`. V (code): https://github.com/moby/buildkit/blob/v0.34.2/client/diskusage.go#L79-L88
- **`all = false`** skips `internal` and `frontend` records and shared ones. V (code): https://github.com/moby/buildkit/blob/v0.34.2/cache/manager.go#L1215-L1220
- **Worker-level space keys feed only the default policy.** Once any `[[gcpolicy]]` is set, the worker-level `reservedSpace`, `maxUsedSpace` and `minFreeSpace` aren't used. V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/main.go#L1056-L1080
- **How one policy prunes:**
  - With no space field set, it deletes every matching record unused for longer than `keepDuration`.
  - With a space field set, it computes a byte target from the three fields and stops as soon as total usage is under it, so records older than `keepDuration` survive while usage is under the cap.
  - V (code): https://github.com/moby/buildkit/blob/v0.34.2/cache/manager.go#L1147-L1177 and https://github.com/moby/buildkit/blob/v0.34.2/cache/manager.go#L1235-L1240
- **So "drop anything unused for two weeks" and "stay under a cap"** take two policies: one with only `keepDuration`, one with only space fields. I: from the code above.
- **Default policy when none is set,** in order:
  1. `source.local`, `exec.cachemount` and `source.git.checkout` unused for 48h, once they use over 512MB.
  2. Anything unused for 60 days, under the worker's space limits.
  3. Unshared cache, under the space limits.
  4. Everything (`all`), under the space limits.
  - V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/gcpolicy.go#L71-L113
- **Default space limits** when no worker-level key is set: reserved 10% capped at 10GB, free 20%, max 80% capped at 100GB. V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/gcpolicy_unix.go and https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/config/gcpolicy.go#L115-L129
- **When GC runs:** one second after startup and one second after each build, throttled to at most once a minute. There's no separate timer. V (code): https://github.com/moby/buildkit/blob/v0.34.2/control/control.go#L143-L157 and https://github.com/moby/buildkit/blob/v0.34.2/control/control.go#L427-L430

## Registry mirrors

- **Config:** `[registry."docker.io"]` with `mirrors = ["host:port", "host/path"]`, `http`, `insecure`, `ca`, and `[[registry."docker.io".keypair]]`. The docs show a mirror with a path (`core.harbor.domain/proxy.docker.io`). V: https://github.com/moby/buildkit/blob/v0.34.2/docs/buildkitd.toml.md
- **Any registry can have mirrors:** the resolver looks up the image's registry host in the `[registry.*]` map, so `[registry."ghcr.io"]` and `[registry."mcr.microsoft.com"]` work the same way. `docker.io` maps to `registry-1.docker.io` for the upstream. V (code): https://github.com/moby/buildkit/blob/v0.34.2/util/resolver/resolver.go#L128-L171
- **Mirror path:** a mirror `host/path` is requested at `host/v2/path/<repository>/...`. V (code): https://github.com/moby/buildkit/blob/v0.34.2/util/resolver/resolver.go#L174-L184 and https://github.com/moby/buildkit/blob/v0.34.2/util/resolver/utils.go#L9-L22
- **Mirrors are pull and resolve only;** the upstream comes after them with push too. V (code): https://github.com/moby/buildkit/blob/v0.34.2/util/resolver/resolver.go#L135-L169
- **Falling back:** containerd's resolver, which BuildKit vendors (v2.4.2), tries hosts in order and moves to the next on a request error, a 404 or another non-2xx answer. V (code): https://github.com/containerd/containerd/blob/v2.4.2/core/remotes/docker/resolver.go#L313-L383
- **Plain HTTP to a mirror:**
  - The docs' example comments `http = true` under `[registry."docker.io"]` as "Use plain HTTP to connect to the mirrors".
  - In the code, a mirror's `http` and `insecure` come from the mirror host's own entry, `[registry."<mirror host:port>"]`. The settings under `[registry."docker.io"]` apply to the upstream host.
  - The docs also show the second form: `[registry."yourmirror.local:5000"] http = true`.
  - Without `http` set, only localhost addresses use HTTP.
  - V: https://github.com/moby/buildkit/blob/v0.34.2/docs/buildkitd.toml.md and V (code): https://github.com/moby/buildkit/blob/v0.34.2/util/resolver/resolver.go#L28-L41 and https://github.com/moby/buildkit/blob/v0.34.2/util/resolver/resolver.go#L135-L144

## Many clients on one buildkitd

- **`max-parallelism`** under `[worker.oci]` (or `--oci-max-parallelism`) limits parallel build steps across the daemon. Unset or 0 means no limit. V: https://github.com/moby/buildkit/blob/v0.34.2/docs/buildkitd.toml.md and V (code): https://github.com/moby/buildkit/blob/v0.34.2/cmd/buildkitd/main_oci_worker.go#L327-L330
- **Shared work:** identical vertices running at the same time are deduplicated across builds. Parallel builds that need the same image pull it once. V: https://github.com/moby/buildkit/blob/v0.34.2/docs/dev/solver.md
- **Cache mount `sharing`:**
  - `shared` (default): "can be used concurrently by multiple writers".
  - `private`: "creates a new mount if there are multiple writers".
  - `locked`: "pauses the second writer until the first one releases the mount".
  - The docs use `locked` for apt, which "needs exclusive access to its data".
  - V: https://github.com/moby/buildkit/blob/v0.34.2/frontend/dockerfile/docs/reference.md#run---mounttypecache
- **Cache mounts are daemon-wide:** a mount is keyed by its `id` (default: the target path), plus the `from` source if set. Every build on the daemon with the same key gets the same directory, whichever client started it. V (code): https://github.com/moby/buildkit/blob/v0.34.2/solver/llbsolver/mounts/mount.go#L68-L98
- **Cache mount contents** persist between builds without invalidating the step's cache. "Your build should work with any contents of the cache directory as another build may overwrite the files or GC may clean it". They aren't in exported cache (`--cache-to`). V: https://github.com/moby/buildkit/blob/v0.34.2/frontend/dockerfile/docs/reference.md#run---mounttypecache
- **A documented limit on concurrent clients per daemon:** **not found**.

## `--load` with the remote driver

- **Built images don't appear in the client's Docker by themselves;** `--load` is needed, or `default-load=true` on the builder. V: https://docs.docker.com/build/builders/drivers/remote/ and https://docs.docker.com/build/builders/drivers/
- **How it works:**
  - buildx opens an image load (`ImageLoad`) on the local Docker daemon, and BuildKit's exporter streams the image tarball to buildx through the session, which writes it into that load.
  - The format is OCI when the daemon supports the OCI importer (the containerd image store), otherwise the Docker format. The Docker format can't carry multi-platform images or attestations.
  - V (code): https://github.com/docker/buildx/blob/v0.38.2/build/opt.go#L495-L541 and https://github.com/docker/buildx/blob/v0.38.2/util/dockerutil/client.go#L34-L60
- **The whole image crosses each time:** the tarball holds every layer, whatever the daemon already has. I: from the code above; Docker's docs show the steps "exporting layers", "sending tarball" and "importing to docker". V: https://docs.docker.com/build/builders/drivers/
- **Size or speed figures:** **not found** in the docs.
