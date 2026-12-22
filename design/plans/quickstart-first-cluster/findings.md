# Findings

Checked on `main` at `f9346b71`, 2026-12-22, with a project made by `init` and `cluster add` with flags only. No cluster was started.

- **#639 stands.** `autark8s check` fails `alloy-syntax`: `component "prometheus.remote_write.default.receiver" does not exist`. The template is `cli/internal/project/kubernetes/controllers.yaml.tmpl`. With `infra:alloy:write-remote` and its credential the checks pass.
- **#418 stands in what `cluster add` writes:** one control plane, no worker (`cli/internal/project/cluster.yaml.tmpl`). No check says so. `kubernetes/cluster/` gives Flux no toleration for the control plane's taint. Flux staying Pending was not seen again here; the issue has it from a run.
- **16 GiB is too little for the smallest cluster.** The VMs take 14336 MiB and `host add` keeps 8192 for the host. On a host of 15360 MiB, `host-capacity` passes only with `reserve_mib` at 1024, under the 1 to 2 GiB per VM that [Topology](../../../docs/project/topology.md) gives.
