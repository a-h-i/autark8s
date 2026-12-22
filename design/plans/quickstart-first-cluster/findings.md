# Findings

Checked on `main` at `f9346b71`, 2026-12-22, with a project made by `init` and `cluster add` with flags only. No cluster was started.

- **#639 stands.** `autark8s check` fails `alloy-syntax`: `component "prometheus.remote_write.default.receiver" does not exist`. The template is `cli/internal/project/kubernetes/controllers.yaml.tmpl`. With `infra:alloy:write-remote` and its credential that check passes.
- **#418 stands in what `cluster add` writes:** one control plane, no worker (`cli/internal/project/cluster.yaml.tmpl`). No check says so. `kubernetes/cluster/` gives Flux no toleration for the control plane's taint. Flux staying Pending was not seen again here; the issue has it from a run.
- **16 GiB is too little for the smallest cluster.** The VMs take 14336 MiB and `host add` keeps 8192 for the host. On a host of 15360 MiB, `host-capacity` passes only with `reserve_mib` at 1024, under the 1 to 2 GiB per VM that [Topology](../../../docs/project/topology.md) gives.
- **A new cluster's platform release had no digest.** `cluster add` wrote the tag alone, and `autark8s check` and `cluster bootstrap` both refuse that (`cli/internal/platform/platform.go`). The first run of the checks missed it, as it set `AUTARK8S_PLATFORM`, which skips the digest. v0.1.3 refuses the same.
- **A new cluster's root has no `.terraform.lock.hcl`,** and `tofu-validate` fails without one. `cluster sync` writes it, after the page's check. `tofu init -backend=false` in the root is enough: seen with the modules of v0.2.0-rc.2.

## The one-server walk, 2026-12-22

The page followed on the dev platform: one server of 32 GiB with 4 cores, `reserve_mib` at 8192. The platform's artifact came from the namespace's registry, and the checks ran with `AUTARK8S_PLATFORM`, so the signed release was not exercised.

- **The cluster syncs:** both nodes, all five Kustomizations and all nine HelmReleases Ready.
- **Alloy stays Ready with no ingest to reach:** three pods, no restart in 13 minutes. A longer time was not looked at. It keeps `write-remote` as what `cluster add` writes in iteration 2.
- **An 8192 MiB worker is enough for the base:** requests take 4760 of 6343 MiB allocatable.
- **The page lacked** the branch `main` and its upstream for the first push, a second `mise install` after `mise lock`, the version of the `rfc2136` driver, and what `kubectl` says before Flux's types exist.

## The two-server walk, 2026-12-22

Two servers of 16 GiB on a vSwitch, the control plane on one and the worker on the other. The worker's had `reserve_mib` at 6144, as the workstation had no room for a 32 GiB server.

- **The cluster syncs,** with the same layers and releases Ready, and Alloy without a restart for 11 minutes.
- **"More than one server" lacked nothing.**
- **`mise lock` moves two tools:** mise installs `ansible-core` and `prettier`, which have dependencies of their own, in a folder named after the hash of the locked ones. Installed before the lock, they are missing after it. Locking first fails on a clean machine: `mise lock` needs `uv` installed to resolve `ansible-core`. Install, lock, install leaves none missing. Seen with mise 2026.12.12, with no tool on `PATH`.
- **Without a worker the bootstrap itself stops:** it waits 10 minutes for the Flux Operator (`installFlux` in `cli/internal/bootstrap/install.go`), whose chart at 0.65.0 has no toleration for the control plane's taint. Run again once a node takes the pod, the same `helm upgrade --install` succeeds. Seen with that chart on a k3s control plane with stand-in nodes and the pod's readiness set by hand: it shows that helm retries, not that the operator starts. A release at `pending-install` refuses the next run; that state was set by hand, and what a killed helm or Ctrl-C leaves was not looked at.

## The second two-server walk, 2026-12-22

The page at one unchanged version, from a clean home, with the CLI of #1034 and `AUTARK8S_PLATFORM` unset; the artifact from a private registry, with `--digest`.

- **The checks, the sync and the bootstrap work without the override,** and the same layers and releases are Ready. Alloy had no restart in 12 minutes.
- **Servers not connected on the vSwitch make the sync hang** at the worker's `talos_machine`, with no hint of the cause. The walker's own set-up had failed to connect them; a second sync finished.
- **Not covered:** `cluster add` reading the digest from `ghcr.io` for a cluster that is then bootstrapped.

## The short page, and a published release

Two runs on the dev platform on 2026-12-22, each with one server of 32 GiB and the prompts answered on a terminal.

- **The page works as written:** `init` to every layer Ready took 26 minutes, and 21 in the second run, nearly all of it waiting. A pushed namespace arrived in 81 and 66 seconds.
- **Flux takes a published release:** in the second run the modules, the collection and the artifact were those of v0.2.0-rc.2, with the digest `cluster add` found by itself. The OCIRepository was Ready and `SourceVerified`; a copy with another signer was refused. The CLI was built from the branch, as rc.2's writes no digest.
- **What it takes:** the server's QEMU peaked at 16.9 GiB of memory and 11 GiB of disk, the tools at 4.1 GiB of disk.
- **The page for one's own machine** lacked the deploy key in the second run, which added it by the command the page has now. Its later changes were tried alone.
- **Not shown:** the final page from start to end in one run, installing the dev platform's package, `sops edit`, a real server, a real DNS provider, macOS.
