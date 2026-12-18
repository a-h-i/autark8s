# Iteration 1: driver images and archives, the bridge's driver sidecars, ADI's first release

Status: approved 2026-12-18

Serves [outline.md](../outline.md): "each driver runs beside the bridge as a sidecar, serving gRPC on a Unix socket", and the assumption that a driver ships both as an image and as an archive. Decisions in force: "Drivers ship as their own images", "Each driver runs as a sidecar serving gRPC on a Unix socket", "ADI is versioned apart", "The bridge's names", "bridge.yaml is a hash-named ConfigMap".

**Done when:**

- `images/adi-bridge` holds `adi-bridge` alone; `images/adi-driver-<driver>` holds `autark8s-dns-<driver>` alone, for azure, google, rfc2136 and route53. Each builds for linux/amd64 and linux/arm64, and `images.yaml` scans each.
- The bridge dials `<sockets>/<provider>.sock` and runs no driver itself. Both of its pods run a driver sidecar per provider, from that driver's image.
- A signed tag `adi/bridge/vX.Y.Z` or `adi/drivers/<driver>/vX.Y.Z` on main, whose part's adi-live workflow passed on the tagged commit, publishes that part: the image, both architectures, scanned, pushed and cosign-signed; for a driver also its archives on a GitHub release of the tag.
- `adi/bridge/live/run` passes with the RFC 2136 driver as a sidecar, in CI and on gobag.

## The names this plan uses

The brief says `ghcr.io/a-h-i/autark8s/<part>` and `adi/<part>/vX.Y.Z`. The tag must be Go's module tag, so `<part>` is the module's folder below `adi/`: `bridge`, `drivers/azure`. Images and archives:

|                  | Name                                                                                                                                                                 | Why                                                                                                                            |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| Tags             | `adi/bridge/vX.Y.Z`, `adi/drivers/<driver>/vX.Y.Z`                                                                                                                   | Go's module tags, as decided                                                                                                   |
| Images           | `ghcr.io/a-h-i/autark8s/adi-bridge`, `ghcr.io/a-h-i/autark8s/adi-driver-<driver>`, tagged `X.Y.Z`                                                                    | the bridge's decided name kept; image name = `images/` folder name                                                             |
| Archives         | `autark8s-dns-<driver>-X.Y.Z-<os>-<arch>.tar.gz`, linux and darwin, amd64 and arm64, with `SHA256SUMS`, on the GitHub release of the driver's tag                    | the name decided in "ADI names"; the CLI's platforms                                                                           |
| A project's mise | `"github:a-h-i/autark8s" = { version = "0.1", version_prefix = "adi/drivers/azure/v", matching_regex = "^autark8s-dns-azure-" }` under an alias `autark8s-dns-azure` | `version_prefix` tried: `mise ls-remote "github:a-h-i/autark8s[version_prefix=v]"` lists `0.1.1`; `X.Y` takes the newest patch |

Rejected: `ghcr.io/a-h-i/autark8s/adi/drivers/azure` (mirrors the tag, but renames the decided `adi-bridge`); `…/autark8s-dns-azure` (repeats the repo's name).

## The pod's shape (what iteration 2 renders)

Both pods that run the bridge, the Deployment `adi-bridge` (`rfc2136`) and external-dns (its `webhook` sidecar), have:

- **A volume `adi-sockets`:** an `emptyDir` (`medium: Memory`, `sizeLimit: 16Mi`) mounted at `/run/adi` in the bridge's container and in every driver's. The platform's manifests bring it.
- **Every container as user and group 65532** (the pod's `securityContext`): a driver's socket has mode 0600. The platform's manifests bring it.
- **A driver per provider, which the cluster adds:** a native sidecar in `initContainers`, with `restartPolicy: Always`:

  ```yaml
  initContainers:
    - name: driver-<provider>
      image: ghcr.io/a-h-i/autark8s/adi-driver-<driver>:X.Y.Z
      restartPolicy: Always
      args: [serve, --socket, /run/adi/<provider>.sock]
      securityContext: { allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: { drop: [ALL] } }
      resources: { requests: { cpu: 5m, memory: 64Mi } }
      volumeMounts:
        - { name: adi-sockets, mountPath: /run/adi }
  ```

  In the Deployment, a patch adds one for each provider. In external-dns, the HelmRelease's `values.initContainers` holds the one for the provider that instance serves.

- **The bridge finds the driver by the provider's name:** `/run/adi/<provider>.sock` (`--sockets` changes the folder). bridge.yaml's `driver` must match the name the driver gives in `version`, or the bridge doesn't start.
- **Credentials stay with the bridge:** `writers/<provider>` is mounted in the bridge's container and sent with each call. A credential that names a file (`federated_token_file`, `web_identity_token_file`) is read by the driver, so that file is mounted in the driver's container.

## Files

- `adi/bridge/driver.go`: dials a provider's socket and checks the driver once; no exec, no PATH. `config.go`, `provider.go`: a socket per provider.
- `adi/bridge/cmd/adi-bridge/main.go`: `--sockets <folder>`, `/run/adi` by default.
- `images/adi-bridge/Dockerfile`: the bridge alone, cross-compiled (`--platform=$BUILDPLATFORM`, `TARGETOS`/`TARGETARCH`).
- `images/adi-driver-{azure,google,rfc2136,route53}/Dockerfile` (+ `.dockerignore`): one driver each, same shape, distroless static nonroot, `ENTRYPOINT ["/usr/local/bin/autark8s-dns-<driver>"]`.
- `kubernetes/controllers/adi-bridge/deployment.yaml`: the `adi-sockets` emptyDir at `/run/adi`; pod `runAsUser`/`runAsGroup` 65532 so a socket of mode 0600 is the bridge's too. Its header says the cluster adds a driver sidecar per provider.
- `kubernetes/controllers/external-dns/provider/adi/`: the same emptyDir mounted in the webhook; the header says the cluster adds the provider's driver in `initContainers`.
- `adi/bridge/live/cluster/controllers/*-patch.yaml`, `adi/bridge/live/run`: a sidecar per provider from `adi-driver-rfc2136`, built and loaded like the bridge's image.
- `scripts/adi-release-gate`: the gate. `scripts/build-adi-archives`: a driver's archives and `SHA256SUMS`.
- `.github/workflows/adi-release.yaml`: on `adi/**` tags.
- `adi/README.md`, `docs/contributing/release-flow.md` (a section "ADI's releases"), `SECURITY.md` (scope names ADI), `design/plans/dns-drivers/README.md` (iteration row; "Shipped in tree" says what this builds).

## Steps

1. **The bridge dials sockets.** Replace `findDriver`/`start` with `dialDriver(ctx, provider, config, sockets)`: `client.Dial(<sockets>/<provider>.sock)`, then `Version` until it answers or 20 s pass (the sidecar may start after; the liveness probe restarts at 30 s), refusing a driver whose `version.driver` isn't the provider's `driver` or that doesn't speak `sdk.Protocol`. gRPC reconnects by itself when a sidecar restarts. One sidecar per provider, so two providers on one driver are two sockets. Tests in `driver_test.go`, the echo driver now served with `sdk.Main`'s `serve` from the test binary on a temp socket:
   - a provider's calls reach its own socket, with its own settings and credentials (two providers, one driver);
   - a socket that appears 1 s after start is waited for;
   - no socket within the limit: `Open` fails naming the socket;
   - a socket served by driver `other` for a provider of driver `echo`: refused, naming both;
   - a driver that restarts between calls: the next call succeeds.
     Commit.
2. **Images.** The bridge's Dockerfile builds only the bridge; four driver Dockerfiles. `scripts/scan-image adi-bridge adi-driver-rfc2136` passes locally; `docker buildx build --platform linux/amd64,linux/arm64` builds each. Commit.
3. **Manifests and the live test.** As in Files. `kustomize build adi/bridge/live/cluster/controllers` shows `driver-main` and `driver-second` in both pods. Run `adi/bridge/live/run` on gobag. Commit.
4. **The gate.** `scripts/adi-release-gate <tag>` prints the part (`bridge`, `drivers/azure`) when: the tag matches `^adi/(bridge|drivers/[a-z0-9]+)/v[0-9]+\.[0-9]+\.[0-9]+$` and the part's folder exists at the tag; the commit is on origin/main; `adi-live-<bridge|driver>` has a completed, successful push or workflow_dispatch run whose `headSha` is the commit. `tests/scripts/adi-release-gate.bats`, with release-gate.bats's `gh` stub: passes on a push run; passes on a dispatch run; refuses a failed run, a run on the parent commit only, no run, a commit off main, `adi/sdk/v1.0.0` and `adi/drivers/azure/v1.0` (malformed), `adi/drivers/nope/v1.0.0`. Commit.
5. **Archives.** `scripts/build-adi-archives <tag> <dir>` builds `autark8s-dns-<driver>` for the four platforms with `-trimpath -ldflags "-s -w -X main.version=X.Y.Z"` and writes each archive (the binary at `bin/autark8s-dns-<driver>`, as in the CLI's archive, which mise already installs) and `SHA256SUMS`. `tests/scripts/build-adi-archives.bats`: on `adi/drivers/rfc2136/v0.0.1` it writes 4 archives and SUMS that verify, the linux/amd64 binary answers `version` with driver version `0.0.1`; a bridge tag is refused. Commit.
6. **The workflow.** `adi-release.yaml`, on `push: tags: ["adi/**"]` and `workflow_dispatch` (tag, `publish` off by default, as release.yaml):
   - `gate`: `verify-release-tag` against main's keys, then `adi-release-gate`;
   - `image`: QEMU + buildx, build both platforms, load the amd64 one and run `trivy` on it as scan-image does (a fixed finding fails), then push `ghcr.io/a-h-i/autark8s/<image>:X.Y.Z`, `cosign sign --yes <image>@<digest>`, `actions/attest-build-provenance` with `push-to-registry`; with `publish` off it builds and scans only;
   - `archives` (drivers only): `build-adi-archives`, attest, `gh release create <tag> --verify-tag --latest=false --title "autark8s-dns-<driver> vX.Y.Z"`, its notes one line naming the image.
     `actionlint`/the `workflows` check pass. Commit.
7. **Pages.** `adi/README.md`: the bridge and its sidecars, the images, how a driver is released and installed with mise; `docs/contributing/release-flow.md` "ADI's releases": the tags, the gate, what is published, the commands; `SECURITY.md` scope; the plan's README. Commit, push, PR with `DO NOT MERGE`.

## What could bite

- **The socket's mode is 0600** (`sdk/main.go` `listen`): a driver and the bridge must run as one user. The pod sets 65532 for every container; an outside driver image must not need another user. Live test covers it.
- **The sidecar starts after the bridge,** or restarts: step 1's wait and gRPC's reconnect. In external-dns's pod the driver goes in `initContainers` with `restartPolicy: Always` (a native sidecar, so it outlives nothing and starts first); the same in the Deployment.
- **A credential that names a file** (`federated_token_file`, `web_identity_token_file`) is read by the driver, so that file is mounted in the driver's container, not the bridge's. Said in the README; iteration 2 renders it.
- **An ADI GitHub release must never be the repo's Latest:** `autark8s` installs follow it. Always `--latest=false`; `last-release` already filters `v*` tags.
- **A commit that didn't touch a part has no adi-live run on it.** The gate says to run `gh workflow run adi-live-<part>.yaml --ref main` with main at that commit.
- **Driver Dockerfiles copy all of `adi/`;** each `.dockerignore` keeps the other drivers out so a change to one doesn't rebuild the rest.
- **The Azure live test's OIDC environment** may restrict to branches: the gate reads existing runs, it starts none.
- **For iteration 2:** a driver sidecar has no probe, and the bridge's `/healthz` says nothing of its drivers, so a driver that hangs with its process alive is never restarted. One broken driver also keeps the Deployment's bridge from starting for every provider. The images have no shell and gRPC probes need TCP: a readiness that calls each driver's `Version`, or an SDK `probe --socket` command for an exec probe.

## Pull requests

One, on `a-h-i/adi-dns-1`.

## Proven live

`adi/bridge/live/run` on gobag, and adi-live-bridge in the PR's CI. The release workflow with `publish` off on a test tag of this branch is not possible without a signed tag on main; it is proven by the first real tag after merge, which needs Ahmed's signed tag. Not proven here: the push to ghcr and cosign signing.

## Out of scope

`cluster sync` rendering the sidecars (iteration 2); publishing ADI 0.1.0 itself (a signed tag by Ahmed after merge); the SDK's tag `adi/vX.Y.Z` (no artifact).

## Decisions this plan makes

1. The names in the table above.
2. The bridge keeps no exec path: in a cluster a driver must serve gRPC; exec stays enough for the CLI.
3. A sidecar per provider, not per driver: a socket per provider, so two accounts at one cloud never share a process.
4. Drivers in `initContainers` as native sidecars (Kubernetes ≥ 1.29).
5. The gate counts a push or a hand-started run of the part's adi-live workflow on the exact commit; ADI tags are signed like the platform's.
