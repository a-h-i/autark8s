# Findings

From walks of the page on the dev platform on 2026-12-22, and from the code.

## A cluster without a worker

- **`cluster add` writes one control plane and no worker** (`cli/internal/project/cluster.yaml.tmpl`), and no check says so.
- **The bootstrap itself stops:** it waits 10 minutes for the Flux Operator (`installFlux` in `cli/internal/bootstrap/install.go`), whose chart at 0.65.0 has no toleration for the control plane's taint.
- **Run again once a node takes the pod, the same `helm upgrade --install` succeeds.** Seen with that chart on a k3s control plane with stand-in nodes and the pod's readiness set by hand: it shows that helm retries, not that the operator starts.
- **A release at `pending-install` refuses the next run.** That state was set by hand. What a killed helm or Ctrl-C leaves was not looked at.

## What the worker needs

- **8192 MiB is enough for the base:** requests take 4760 of 6343 MiB allocatable.
- **A host of 16 GiB is too small for both VMs.** They take 14336 MiB, and `host add` keeps 8192 for the host. At 15360 MiB, `host-capacity` passes only with `reserve_mib` at 1024, under the 1 to 2 GiB per VM that [Topology](../../../docs/project/topology.md) gives.

## What no walk showed

- The page from start to end in one run on a real server, with a real DNS provider, or from macOS.
- `sops edit`, and installing the dev platform's package.
