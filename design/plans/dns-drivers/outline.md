# `cluster sync` makes a cluster's DNS: outline

Status: approved 2026-12-18

- **Why:** DNS is the only reason an adopter edits a cluster's OpenTofu root. Every cluster carries a near-identical `dns.tf`.
- **What changes:** `autark8s cluster sync <cluster> --apply` makes all of a cluster's DNS through ADI drivers. We know it worked when a project runs its clusters with no `dns.tf` and no zone was recreated.
- **Demo moment:** a fresh cluster with two providers. The dry run lists the zones, delegations, records, writers and the bridge with its driver sidecars. `--apply` makes them; then Grafana's name resolves and gets a certificate.
- **First version:**
  - the cluster's infra zone, its delegation, and the API record;
  - app zones on any number of providers, each with its delegation;
  - a writer per provider, made by the driver or stated by the operator;
  - the bridge, rendered: one external-dns per provider, a driver sidecar each;
  - `check` and the dry run refuse a topology that needs a capability the driver lacks.
- **Not doing:** deleting an app zone when a cluster goes: zones belong to the project, and only that cluster's rights are revoked.
- **Zones are shared:** clusters can share an app zone or its parent (`dev.example.app` and `stage.example.app` under `example.app`, which a cluster autark8s doesn't run may serve). Each cluster gets its own writer on a shared zone; external-dns's owner ID keeps their records apart.
- **A failure even if it works:** a sync that recreates or deletes a zone it didn't make.
- **Costly choices, decided:**
  - The first version covers infra and app zones, so `dns.tf` goes in one step.
  - Each driver runs beside the bridge as a sidecar, serving gRPC on a Unix socket.
  - The names an adopter writes:
    - in `autark8s.yaml`: `dns.infra.zone`, `dns.infra.provider`, and `dns.providers.<name>.driver`, `.settings` and `.credentials` (`dns/<name>.sops.yaml`);
    - in `autark8s.yaml`, the project's app zones: `dns.zones.<zone>` with `provider` and, for a zone sync makes, `parent`;
    - in the topology: `dns.app_zones`, a list of those zones' names;
    - in each cluster: `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`, with the rendered files under `controllers/generated/`.
  - `cluster sync` moves a v0.1 cluster off `dns.tf` once the project states its DNS: it takes over the zones `dns.tf` made, adds markers, deletes nothing at a provider, and removes `dns.tf`. `autark8s update` does nothing for DNS.
- **Assuming:**
  - The CLI runs a driver locally in its exec form, installed by mise, so a driver ships both as an image and as an archive.
  - Sync makes DNS before bootstrap, because bootstrap reaches the API by name.
  - The order within one run is zones, then delegations, then records, then writers, then the rendered files.
