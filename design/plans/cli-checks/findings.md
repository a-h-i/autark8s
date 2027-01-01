# Findings

Run on 2026-12-31 on `main` at e21386ee, with kubeconform 0.8.0, flux 2.10.2, cosign 3.1.7 and OpenTofu 1.13.13, unless it says otherwise. The projects were throwaway copies of `fixture-projects/forgejo`, and the servers ran on localhost.

## Topology

- **OpenTofu refuses four faults that `check` passes:** too many exclusive vCPUs, exclusive and shared cores that overlap, an unknown storage pool, and VMs on two hosts without a vSwitch. All 25 checks passed on each, and so did `cluster sync --check`. Run at 88e25b9c.
- **Two hosts with one `libvirt_uri` pass `topology-schema` and `host-capacity`.** The topology module then gives both hosts the same server.
- **Who shares a `libvirt_uri` today:** only tests, which use `qemu:///system` for several hosts. Searched: `docs`, `design`, `examples`, `fixture-projects`, `cli`, `tests`, `mise-tasks`, `scripts`, `ansible`, `dev-platform` and `tofu/modules`.
- **Two clusters with exclusive VMs on one host get the same cores.** `ci-cp-1` and `observability-worker-3`, two vCPUs each on `xeon-e3-1275v6`, were both pinned to 0 and 4. `topology-schema`, `host-capacity` and the module's plan passed. The module counts within one cluster (`exclusive_offset` in `tofu/modules/topology/main.tf`).
- **Three more pass the checks and fail the plan.** A cluster on a vSwitch without a `vlan`, and a host port with 38 MACs (the second run by the plan's reviewer). The limit of nine hosts is in the module only, which was read and not run.
- **Issue 932:** its plan, [#2034](https://github.com/a-h-i/autark8s/pull/2034), was closed unmerged on 2026-12-31. The facade already takes a cluster without VMs (`WholeCluster` in `cli/internal/topology/cluster.go`). The new rules are about VMs or host files, so such a cluster breaks none of them.

## The runner

- **There is no limit today:** 60 checks of 2 s each ended in 2.0 s on 24 threads.
- **Trees are laid out before every run,** also for `--only topology-schema` (`Run` in `cli/internal/check/check.go`).
- **With a build that fails,** `--only` passes `alert-rules`, `alertmanager-config`, `substitution`, `certificate-issuers` and `lb-pools`. They leave the report to `kustomize`, which was not chosen.
- **No two checks conflict:** each writes to its own temporary folder or to a cache made for sharing. gitleaks ran 57 times beside a cache that changed all the time, without a failure. OpenTofu locks its provider cache: of two runs at once, one fetched the archive and the other waited without receiving a byte.
- **Offline with empty caches,** `kustomize` had printed nothing after 50 s.

## Downloads

Attempts, by what the server answers:

| Tool          | 500, 503                       | 429 with `Retry-After: 2` | 404 | Silent server                                                                       |
| ------------- | ------------------------------ | ------------------------- | --- | ----------------------------------------------------------------------------------- |
| `kubeconform` | 3, after 1 s and 2 s           | 3, 2 s apart              | 1   | Still waiting at 42 s                                                               |
| `flux`        | 3, after 1 s and 3 s           | 3, after 1 s and 3 s      | 1   | Ends at its `--timeout`                                                             |
| `cosign`      | 3 a request, after 1 s and 3 s | the same                  | 1   | Ends at its `--timeout`                                                             |
| `tofu`        | 3 for an archive (503)         | not run                   | –   | Registry: 2 attempts, 21 s. Archive: still waiting at 55 s, with a tenth of it sent |

OpenTofu modules come from `ghcr.io` by digest in a project, and `tofu-validate` fetches them again on every run, as its `TF_DATA_DIR` is new each time. The fixture takes them by path, so no check of ours shows it. A 503 ended it after 1 attempt. A silent server, and an archive that stopped halfway, still had it waiting at 50 s. It writes to `TMPDIR` as the bytes arrive.

What the numbers rest on:

- **GitHub, 10 s:** three requests took 0.2 to 0.5 s. OpenTofu gives its registry about the same 10 s. Three attempts is what the tools make.
- **Release, 2 min:** its files are 0.6 MB compressed, so a line of 5 KB/s is enough.
- **Signature, 1 min:** a guess. How much `cosign` fetches was not measured.
- **Silence, 60 s:**
  - `kubeconform` stores a schema once it is whole, and the largest is 0.9 MB: a line of 15 KB/s is enough. All 51 are 7.6 MB, and the check took 13 s with none cached.
  - With every schema cached nothing arrives, and the whole check takes 6 s, so 60 s leaves ten times that.
  - `tofu` writes an archive to `TMPDIR` as it arrives. A slow one grew steadily for 45 s and was fetched whole.
- **Modules:** 250 KB unpacked, 1.3 s.
- **Providers:** 180 MB unpacked, 3.5 s on this line. The largest is 87 MB unpacked.
