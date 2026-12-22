# Zot

Facts about Zot v2.1.23 as a pull-through cache, its Helm chart, retention, access control and use as a Docker daemon mirror, gathered on 2026-11-09.

## Release, images and chart

- **Current stable:** v2.1.23, marked "Latest" on GitHub, published 2026-11-02. V: https://github.com/project-zot/zot/releases/tag/v2.1.23
- **Images** on `ghcr.io`, multi-arch:
  - `ghcr.io/project-zot/zot`: the full build, with every extension compiled in, sync among them. Search (with CVE scanning), UI and mgmt are on in its default config; sync and the others need configuring.
  - `ghcr.io/project-zot/zot-minimal`: no extensions, only the distribution spec. So no sync.
  - `zot-linux-amd64` and `zot-linux-amd64-minimal` are the names of the release binaries, not images.
  - V: https://zotregistry.dev/v2.1.23/general/releases/
- **The full image's default config** listens on `0.0.0.0:5000`, stores in `/var/lib/registry`, and sets `http.compat: ["docker2s2"]`. V: same page
- **Helm chart:** `zot`, version `0.1.134` (published 2026-11-11), appVersion `v2.1.23`.
  - OCI: `oci://ghcr.io/project-zot/helm-charts/zot`.
  - Helm repo: `https://zotregistry.dev/helm-charts`.
  - V: https://github.com/project-zot/helm-charts/blob/main/README.md and https://github.com/project-zot/helm-charts/releases/tag/zot-0.1.134
- **0.1.133 and 0.1.134** have no release notes and keep appVersion `v2.1.23`. V: https://github.com/project-zot/helm-charts/releases/tag/zot-0.1.134
- **What the chart renders** (0.1.132):
  - Image `ghcr.io/project-zot/zot:v2.1.23`, one replica.
  - A Deployment by default; a StatefulSet when `persistence: true`, with a `volumeClaimTemplate` (8Gi, `ReadWriteOnce`, `storageClassName` settable) mounted on `/var/lib/registry`.
  - A Service of type `NodePort` on port 5000 by default.
  - Its default `config.json` has no TLS. `mountConfig: true` mounts the `configFiles` ConfigMap on `/etc/zot`.
  - `podSecurityContext` and `securityContext` are empty by default.
  - The Deployment's strategy defaults to `RollingUpdate`; the values file says to use `Recreate` with local storage.
  - Probes use the unauthenticated `/livez`, `/readyz` and `/startupz`.
  - V (code): https://github.com/project-zot/helm-charts/releases/download/zot-0.1.132/zot-0.1.132.tgz (`values.yaml`, `templates/deployment.yaml`, `templates/statefulset.yaml`)

## Sync as a pull-through cache

- **On-demand mode:** with `onDemand: true`, an image is fetched from upstream the first time a client asks for it, stored, and served from local storage after that. Images nobody requests aren't downloaded. V: https://zotregistry.dev/v2.1.23/articles/mirroring/
- **Docker Hub:** "do not use polled mirroring with Docker Hub. Use only on-demand mirroring". V: same page
- **Config keys,** under `extensions.sync`:
  - `enable`, `credentialsFile`, `downloadDir`.
  - `registries[]`, each with:
    - `urls`: one or more upstream URLs, tried in order.
    - `onDemand` (bool), `pollInterval`.
    - `tlsVerify` (default `true`), `certDir`.
    - `maxRetries`; `retryDelay` (required with `maxRetries`); `maxRetryDelay`.
    - `syncTimeout`: for a whole on-demand image sync; it keeps running after the client disconnects. Default 3 hours.
    - `manifestCheckInterval`: how long a cached tag is served without asking upstream. Default `0s`, which asks on every request. Digest requests aren't affected.
    - `onDemandInBackground`: a miss returns 404 at once and syncs in the background.
    - `stream` and `maxConcurrentStreams` (v2.1.23): clients receive blobs while zot downloads them.
    - `reqConcurrent` (default 3), `reqPerSec`, `disableHTTP2`, `maxIdleConnsPerHost`.
    - `onlySigned`, `syncLegacyCosignTags`, `platforms` (periodic sync only).
    - `content[]`: `prefix` (exact path or glob, `*` and `**`), `destination`, `stripPrefix`, `tags.regex`, `tags.excludeRegex`, `tags.semver`, `platforms`.
  - V: same page, and V (code): https://github.com/project-zot/zot/blob/v2.1.23/examples/config-sync.json
- **`preserveDigest`** is deprecated and ignored from v2.1.22. Sync always keeps upstream digests. V: https://zotregistry.dev/v2.1.23/articles/mirroring/
- **Docker-format images need `http.compat: ["docker2s2"]`:** from v2.1.22, sync keeps upstream media types and rejects Docker schema 2 content unless it's set. The docs list "On-demand pull-through cache for all image types" as needing it. V: same page, and https://zotregistry.dev/v2.1.23/admin-guide/admin-configuration/#compatibility-with-other-image-schema-types
- **Modes by setting:** `onDemand: true` with no `content` syncs any image on demand. With `content`, only matching images. V: https://zotregistry.dev/v2.1.23/articles/mirroring/
- **Concurrent requests:** concurrent clients asking for the same uncached image share one sync. V: same page
- **Checking upstream:** a cached tag is checked against upstream with a manifest `HEAD`. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/service.go#L779

## Several upstreams in one Zot

- **By path prefix:** each upstream is its own `registries[]` entry with `content: [{"prefix": "**", "destination": "/<name>"}]`. Zot's own example does this for `index.docker.io` → `/docker.io`, `ghcr.io` → `ghcr.io`, `quay.io`, `gcr.io`, `registry.k8s.io` and `registry.gitlab.com`. V (code): https://github.com/project-zot/zot/blob/v2.1.23/examples/config-popular-registries.json
- **How a client addresses them:** by the local path. With `destination: "/docker-images"`, a pull of `localhost:8080/docker-images/alpine` syncs `docker.io/library/alpine:latest` and stores it as `docker-images/alpine`. V: https://zotregistry.dev/v2.1.23/articles/mirroring/
- **Which upstream serves a request:** a registry entry with `content` takes a local repository only if it matches `<destination>/<prefix>` as a glob. The upstream repository is the local one minus the destination. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/content.go#L154-L216
- **So a request outside every destination** syncs from no upstream and gets a 404. I: from the code above.
- **`stripPrefix`:** `true` removes the source prefix (only the segments before any glob characters); `false` keeps it under the destination. V: https://zotregistry.dev/v2.1.23/articles/mirroring/

## Docker Hub specifics

- **Upstream URL:** a registry with host `registry-1.docker.io`, `docker.io` or `index.docker.io` is treated as Docker Hub (API host `registry-1.docker.io`). V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/service.go#L1740-L1747
- **`library/`:** a one-segment name maps to Docker Hub's `library/` namespace (`docker-images/alpine` → `docker.io/library/alpine`). V: https://zotregistry.dev/v2.1.23/articles/mirroring/
- **`credentialsFile`:** a JSON file mapping a registry host to `username` and `password`. V: same page
- **The key is the host of the entry's first URL** (`urls[0]`), for example `index.docker.io` for `https://index.docker.io`. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/service.go#L1699 and https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/service.go#L1749-L1753
- **Rate limits** per 6 hours: 100 for unauthenticated users, per IPv4 address or IPv6 /64; 200 for an authenticated Personal account; unlimited for Pro, Team and Business. V: https://docs.docker.com/docker-hub/usage/pulls/
- **What counts:** one pull per single manifest; a multi-arch image counts one per architecture. "Version checks do not count towards usage pricing." V: same page

## Upstream hosts, for egress rules (checked 2026-11-19)

- **Docker Hub:** an entry with `index.docker.io` connects to `registry-1.docker.io`. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/service.go#L1740-L1746 and https://github.com/regclient/regclient/blob/v0.11.7/config/host.go#L46-L51
  - Tokens come from `auth.docker.io`, and blobs redirect to `production.cloudfront.docker.com`, from both `registry-1.docker.io` and `index.docker.io`. Measured from a workstation (2026-11-19). **L**
  - Docker's allow-list names `auth.docker.io`, `registry-1.docker.io` and `production.cloudfront.docker.com`. V: https://docs.docker.com/desktop/setup/allow-list/
  - No Cloudflare R2 host was seen for blobs.
- **ghcr.io:** blobs redirect to `pkg-containers.githubusercontent.com`. Measured (2026-11-19). **L** GitHub's meta API lists `*.githubusercontent.com` and `*.ghcr.io` for packages. V: https://api.github.com/meta (`domains.packages`)
- **A registry can move its blob host** without notice. I.

## Retention and garbage collection

- **Retention keys,** under `storage.retention`:
  - `dryRun` (default `false`).
  - `delay`: untagged manifests and referrers are removed only when older. Defaults to `gcDelay`.
  - `policies[]`, each with:
    - `repositories`: globs; `*` matches one level, `**` recursively.
    - `deleteReferrers` (default `false`): delete manifests whose subject is missing.
    - `deleteUntagged` (default `true`).
    - `keepTags[]`: `patterns` (regex), `pulledWithin`, `pushedWithin`, `mostRecentlyPulledCount`, `mostRecentlyPushedCount`.
    - `keepUntagged`: the same four activity rules, for untagged manifests.
  - Durations are Go durations, such as `"336h"`.
  - V: https://zotregistry.dev/v2.1.23/articles/retention/ and V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/config/config.go#L60-L88
- **Rules:**
  - A repository takes the first policy it matches. A repository that matches none keeps everything.
  - Once a policy has a `keepTags` entry, tags matching none of its entries are removed. An empty `keepTags` keeps all tags.
  - Entries in `keepTags` are ORed. Within one entry: `patterns` AND (any of the activity rules).
  - Retention is per repository; counts in one don't affect another.
  - With no policies at all, every tag is kept, and untagged manifests not referenced by an index or artifact are deleted.
  - V: https://zotregistry.dev/v2.1.23/articles/retention/
- **`pulledWithin` also keeps tags pushed within the window,** so a newly synced tag isn't removed before it could be pulled. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/retention/rules.go#L32-L47
- **`keepUntagged`** is for digest-only entries, such as pull-through pulls by digest. Without metadata statistics, untagged cleanup falls back to `delay`. V: https://zotregistry.dev/v2.1.23/articles/retention/
- **Versions:** retention policies came in v2.0.0-rc7 and v2.0.0 (2023-12-18). `keepUntagged` came in v2.1.19 (2026-08-04). V: https://github.com/project-zot/zot/releases/tag/v2.0.0 and https://github.com/project-zot/zot/releases/tag/v2.1.19
- **Testing a config:** `zot verify-feature retention <config>` previews decisions, but runs real GC of orphan blobs, and needs the server stopped for local storage. V: https://zotregistry.dev/v2.1.23/articles/retention/
- **GC keys,** under `storage`:
  - `gc`: on by default.
  - `gcDelay`: default `1h`; blobs younger than it aren't collected.
  - `gcInterval`: default `1h` when `gc` is on and it's unset; `0` runs GC once.
  - `gcTimeWindow`: a daily UTC `HH:MM-HH:MM` window in which periodic sweeps may start.
  - V: https://zotregistry.dev/v2.1.23/articles/storage/ and V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/config/config.go#L881-L888 and https://github.com/project-zot/zot/blob/v2.1.23/pkg/storage/constants/constants.go#L24-L25
- **A doc inconsistency:** the storage page's attribute table says no periodic GC runs without `gcInterval`; its GC table and the code say 1h. V: same pages
- **Retention runs inside GC,** per repository, on GC's schedule. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/storage/gc/gc.go#L210-L211
- **Retention needs the metadata DB,** which Zot starts when retention is configured. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/controller.go#L456-L457
- **Pull time is tracked:** each manifest `GET` Zot serves updates the image's download count and last-pull time. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/routes.go#L621-L631 and https://github.com/project-zot/zot/blob/v2.1.23/pkg/meta/hooks.go#L337-L358
- **Synced images get metadata:** sync writes each image into the metadata DB as it stores it. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/destination.go#L260
- **So synced images have pull times,** and their push time is when they were synced. I: from the code above; served through the same `GetManifest` handler.

## Anonymous access

- **Access control works without authentication** when every policy is an `anonymousPolicy`. Otherwise Zot refuses to start: "access control config requires one of htpasswd, ldap, openid or mTLS authentication or using only 'anonymousPolicy' policies". V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/cli/server/root.go#L979-L1000 and https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/config/config.go#L678-L708
- **Keys:** `http.accessControl.repositories.<glob>.anonymousPolicy`, a list of `read`, `create`, `update` and `delete`. The docs call it "appropriate ... when you want to grant open read-only access". V: https://zotregistry.dev/v2.1.23/articles/authn-authz/ and V (code): https://github.com/project-zot/zot/blob/v2.1.23/examples/config-anonymous-authz.json
- **Authorization is on whenever `accessControl` is set,** with or without authentication. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/routes.go#L132-L144
- **Actions by method,** on every repository route: `GET` and `HEAD` need `read`; `PUT`, `PATCH` and `POST` need `create` (or `update` to overwrite a tag); `DELETE` needs `delete`. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/authz.go#L722-L813
- **The longest matching pattern decides:** for a repository, Zot takes the policy of the longest `repositories` glob that matches it, so `ci/**` overrides `**` under `ci/`. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/authz.go#L171-L201
- **Tried (2026-11-12):** Zot v2.1.23 in podman, with `**` set to `anonymousPolicy: [read]` and `ci/**` to `[read, create, update]`, accepted anonymous pushes and tag overwrites under `ci/`, and refused anonymous pushes to `docker.io/…` and other paths with "authentication required". **L**
- **Not checked:** `/v2/` itself, and the `/livez`, `/readyz` and `/startupz` probes outside `/v2`. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/authz.go#L695-L700 and https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/routes.go#L72-L75
- **On-demand sync still works for a reader:** it runs inside the manifest `GET`, and writes through the image store (`PutImageManifest`, `FullBlobUpload`), not through the HTTP API. V (code): https://github.com/project-zot/zot/blob/v2.1.23/pkg/api/routes.go#L3233-L3344 and https://github.com/project-zot/zot/blob/v2.1.23/pkg/extensions/sync/destination.go#L239-L372

## Zot over plain HTTP

- **Zot serves HTTP when no TLS is configured,** as in the chart's default config. V (code): the chart's `values.yaml` above
- **Zot's docs say** Docker "requires HTTPS for any registry that is not `localhost`"; plain HTTP needs the registry in `insecure-registries`. V: https://zotregistry.dev/v2.1.23/articles/docker/

## Docker daemon mirrors

These are facts about `dockerd` (Docker Engine v29.9.3, published 2026-11-03), as in a Docker-in-Docker sidecar.

- **`registry-mirrors` is for Docker Hub only:** "It's currently not possible to mirror another private registry. Only the central Hub can be mirrored." V: https://docs.docker.com/docker-hub/image-library/mirror/
- **The code agrees:** mirrors are added only for `docker.io` / `index.docker.io`, in both the classic and the containerd image store paths. V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/pkg/registry/service_v2.go#L11-L43 and https://github.com/moby/moby/blob/docker-v29.9.3/daemon/hosts.go#L43-L55
- **A mirror URL may be `http://` or `https://`;** the scheme is required and kept. V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/pkg/registry/config.go#L270-L296 and https://github.com/moby/moby/blob/docker-v29.9.3/daemon/hosts.go#L84-L113
- **A mirror's path gets `/v2` appended after it** in the containerd store path, for "compatibility with legacy mirrors". So `http://zot:5000/docker.io` is requested at `/docker.io/v2/...`, not `/v2/docker.io/...`. V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/hosts.go#L95-L101
- **The containerd image store is the default** for Docker Engine 29.0 and later on fresh installations. V: https://docs.docker.com/engine/storage/containerd/
- **When the classic store is used instead:** when graphdriver data already exists in the data root, when `features."containerd-snapshotter": false`, or when a registered graphdriver is named (`storage-driver` or `DOCKER_DRIVER`). V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/image_store_choice.go#L94-L146
- **`hosts.toml` with the containerd store:**
  - dockerd reads containerd-style `hosts.toml` files from `/etc/docker/certs.d/<registry host>/hosts.toml`, with `_default` as the fallback directory.
  - It's used by the containerd image store's pulls and by dockerd's built-in BuildKit.
  - daemon.json `registry-mirrors` and `insecure-registries` are merged in only when `hosts.toml` doesn't already define a mirror for that host.
  - V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/hosts.go#L26-L55, https://github.com/moby/moby/blob/docker-v29.9.3/daemon/pkg/registry/config.go#L74-L84, https://github.com/moby/moby/blob/docker-v29.9.3/daemon/daemon.go#L1357-L1362 and https://github.com/moby/moby/blob/docker-v29.9.3/daemon/command/daemon.go#L478-L486
- **Zot's docs** describe the same: with the containerd image store, "Docker reads registry mirror configuration from `/etc/docker/certs.d/` rather than from `daemon.json`", one directory per upstream (their example lists `docker.io`, `ghcr.io`, `mcr.microsoft.com` and others), and no restart is needed after a change. V: https://zotregistry.dev/v2.1.23/articles/docker/
- **Zot's `hosts.toml` example** for upstream `quay.io` synced to destination `/quay`:

  ```toml
  server = "https://quay.io"

  [host."https://myreg.example.com/v2/quay"]
    capabilities = ["pull", "resolve"]
    override_path = true
  ```

  `override_path = true` is needed when `destination` isn't `/`; `server` is the fallback when the mirror fails. V: same page

- **Docker's docs don't mention `hosts.toml`** (docker/docs searched on 2026-11-09). **not found**.
- **containerd's `hosts.toml` reference** (dockerd vendors containerd v2.4.2):
  - `[host."http://..."]` entries use plain HTTP; `skip_verify` skips certificate checks.
  - `override_path = true` takes the API root from the URL path instead of adding `/v2`.
  - `capabilities` (`pull`, `resolve`, `push`); `dial_timeout` (default `30s`) bounds the fallback delay.
  - Hosts are tried in order, then `server`. Leaving out `server` in a `_default` file still uses the upstream after the hosts; setting the mirror as `server` uses only the mirror.
  - A mirror request carries the original registry as an `ns` query parameter.
  - V: https://github.com/containerd/containerd/blob/v2.4.2/docs/hosts.md and V (code): https://github.com/moby/moby/blob/docker-v29.9.3/go.mod#L31
- **Classic store and other registries:** without the containerd store, a pull from `ghcr.io` or `mcr.microsoft.com` goes to that registry only; there is no per-registry mirror setting. V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/pkg/registry/service_v2.go#L45-L60
- **Pulling by Zot's own address instead** (`zot:5000/ghcr.io/...`) over HTTP needs `insecure-registries: ["zot:5000"]` (a host or a CIDR). Only `127.0.0.0/8` is insecure by default. V: https://github.com/docker/cli/blob/v29.9.3/docs/reference/dockerd.md#insecure-registries

## As a registry for the dev platform (v2.1.24, tried 2026-12-16)

Tried by hand on Fedora in rootless Podman with a throwaway CA, against CNCF distribution 3.1.4. Both ran rootless with a read-only root and no capabilities, on one port, serving a chain of three from files. **L.**

|                | zot    | zot-minimal | distribution |
| -------------- | ------ | ----------- | ------------ |
| Image          | 253 MB | 111 MB      | 53 MB        |
| Memory at rest | 53 MB  | 28 MB       | 11 MB        |

- **zot serves a new certificate within seconds,** with no restart, when the file is written inside its folder; a file moved in from another folder keeps its SELinux label and is refused. distribution needs a restart.
- **zot has users who read and users who write,** from an `htpasswd` file and its access rules, from its first start; in distribution every user of the file pushes and deletes. With no default access zot answers only its health paths without a credential. Its profiles (`/v2/_zot/pprof/`) are part of the binary and closed to everyone when the configuration names no `adminPolicy`.
- **The platform's artifact** (two artifacts a release, pushed with `flux push artifact` and `oras push` and signed keyless with cosign as referrers) pushed to it and was pulled and verified by Flux's source-controller 1.10.3 on a `kind` cluster, with a credential and the CA given to the `OCIRepository`.
- **Mirroring:** one zot serves `docker.io`, `ghcr.io`, `quay.io` and `registry.k8s.io`, each under its own path, on demand, with no upstream credential; a warm image came in under 2 seconds, about 4 with the upstream out of reach, and containerd on a `kind` node pulled through it. It needs the full image. A rule per mirror's path keeps a push out of it while pulls still fill it. distribution's mirror takes one upstream each, and ends at its start when that upstream cannot be reached.
- **A deleted tag's space comes back by itself** within zot's own interval; distribution needs its `garbage-collect` command run.
- **Each mirror needs a store of its own** (`subPaths`) for its `gcDelay` to be 30 days: zot drops an index none of whose platforms was pulled, as after a lookup of a tag, at the age of `gcDelay`, whatever the retention says. **L (as built)**.
- **An upstream that goes silent** holds a pull for over four minutes before zot serves what it holds; `manifestCheckTimeout` bounds it. At 10 seconds a first pull failed from a round trip of about a second on; at 30 seconds it works at two seconds and fails at three. **L (as built).**
- **It has no limit on the total size,** only on one repository's size and on the count of repositories (`maxRepoBytes`, `maxRepos`; not tried).
- **Not tried:** a Talos node; image automation against it; a workstation that is truly offline.
