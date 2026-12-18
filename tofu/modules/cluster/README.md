# cluster

One cluster's parts that don't belong to one host: its topology, the Talos image, the machine configs, the Talos bootstrap, and the DNS records it needs. A root calls it once, and calls `cluster-host` once per host with its outputs.

- **Inputs:**
  - `project_dir`: the project's root folder, which holds `topology/`, `talos/` and `autark8s.yaml`;
  - `cluster`: the cluster's name. Under `project_dir` it reads `topology/clusters/<cluster>.yaml`, `talos/oidc.yaml`, `talos/<cluster>/secrets.sops.yaml` and `talos/<cluster>/patches/`;
  - `talos_client`: a short-lived Talos client certificate from `autark8s cluster tofu`, ephemeral;
  - `vm_ids`: the domain UUIDs from every `cluster-host` call, keyed by VM name, so Talos waits for the VMs.
- **Outputs:** for the `cluster-host` calls, `cluster`, `hosts`, `vms`, `machine_configs` (sensitive) and `factory_iso_url`; for the root, `api_endpoint`, `node_ips`, `schematic_id`, `installer_image` and `dns_records`.
- **`dns_records`:** a list of `{name, type, value, ttl}`, one per value the cluster needs. It has one entry per host that runs a control plane, by host name: an `A` record on the API hostname (`api_hostname` in the topology), TTL 300, whose value is the host's public `address`, where its API proxy listens ([design/networking/api-proxy.md](../../../design/networking/api-proxy.md)). Entries that share a name and type are one record set. The module has no DNS provider: a root creates the records in the zone of its own DNS provider. The roots' `dns.tf` does it for AWS Route 53 and Azure DNS, and is the one file to replace for another provider ([docs/project/opentofu.md](../../../docs/project/opentofu.md)). A control-plane host without an `address` fails the plan.
- **Providers:** `siderolabs/talos` 0.12.0 and `carlpett/sops` 1.4.1, configured by the root.

## What it builds

- **Talos image:** an Image Factory schematic for metal, with the cluster's extensions, the config read from the `metal-iso` volume and the serial console (`console=ttyS0`, the only console a headless VM has). The factory ISO's URL goes to `cluster-host`.
- **Machine configs:** `talos-config`, from the topology, the secrets bundle, the cluster's own patches, the sign-in settings in `talos/oidc.yaml`, and the trusted roots the topology module reads from `trust.roots` of `autark8s.yaml`.
- **Bootstrap:** `talos-cluster`, once every VM exists.

## Why two modules

- A root's libvirt providers iterate the cluster's hosts (provider `for_each`). OpenTofu 1.13 can pass one instance of such a provider into a module, but not the whole set: "Passing a collection of provider instances into a child module is not allowed."
- So everything that needs a libvirt provider is in `cluster-host`, called once per host with that host's provider, and the rest is here.

## Tests

- **`tests/cluster.tftest.hcl`,** with mocked talos and sops providers, plans the example `ci` and `observability` clusters from `topology/`: the secrets file's path, the hosts, one machine config per VM, and `dns_records` (name, type, value and TTL). It also plans `tests/fixtures/three-controlplanes`, whose control planes run on two hosts: one record per host.
- The secrets bundle is a placeholder in the bundle's shape. The talos provider is mocked, so no config is really rendered: `talos-validate` renders them.
- It runs in `autark8s check`, as the `tofu-test` check.

## Known gaps

- A root's wiring, one `cluster-host` per host with its own provider, has no test: `tofu test` can't mock a provider that uses `for_each`. The `tofu-validate` check runs `tofu validate` on the roots, which checks their types and references.
