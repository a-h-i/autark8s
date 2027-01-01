# topology

Reads one cluster's topology file, every host file, and the other cluster files for the rules across clusters, checks them, and returns ready-to-use values. OpenTofu reads topology only through this module. The exception is a root module's provider blocks: OpenTofu evaluates a provider's `for_each` before any module, so they read the cluster's `hosts` list and those host files directly.

- **Inputs:** `topology_dir`, the path to `topology/`; `cluster`, the cluster's name; `project_file`, optional, the path to the project's `autark8s.yaml`. Without it, the module reads `autark8s.yaml` in the folder above `topology_dir`. A file that doesn't exist means the built-in defaults.
- **Outputs:**
  - `cluster`: the cluster-wide settings, plus `pod_cidr` (`10.(128+id).0.0/16`), `talos_contract`, `api_host` (`api_hostname`, required), `api_endpoint`, the node network derived from the ID (`10.32.<id>.0/24`) with its `prefix_len`, bridge, MTU and `vlan` (null for a cluster in no vSwitch file), the way-out network (`out_name` `<cluster>-out`, `out_bridge` `br-out-<id>`, `out_cidr` `10.33.<id>.0/24`, `out_gateway` its `.1`), each VM's `out_ip` and `out_mac`, the control-plane IPs, and `network.public_routes`: one `{subnet, gateway, table, priority}` per IPv4 subnet of the vSwitch that holds an address block of this cluster (table `210 + i`, priority `2100 + i`, `i` the subnet's index among the file's IPv4 subnets);
  - `hosts`: the listed hosts that have VMs, each with its shared cpuset. The per-host resources iterate these, and the providers every listed host, so a provider outlives its resources;
  - `address_problems`: the messages of every address-block rule the vSwitch file breaks (A1 to A8, in `docs/project/topology.md`); the same list feeds a precondition on `cluster`;
  - `vms`: every VM from every pool, keyed by name, with pinning and addresses resolved.
  - `trust_roots`: the `CERTIFICATE` blocks of every file `trust.roots` of `autark8s.yaml` lists, as PEM text in the order listed; empty when it lists none.
- **Fields and rules:** [docs/project/topology.md](../../../docs/project/topology.md) describes every field, and the rules this module checks.

## What it derives

- **`vcpu_pins`:** an `exclusive` VM takes its host's next free exclusive cores, one per vCPU, in VM-name order. A `shared` VM gets the shared cpuset for every vCPU.
- **`emulator_cpuset`:** the host's shared cores, where a VM's emulator and I/O threads run.
- **From the pool:** `pool`, `role`, `taints`, `user_namespaces` (else `false`) and `max_pods` (the pool's, else the cluster's, else `null`). `labels` are the pool's, plus `autark8s.org/pool`, `topology.kubernetes.io/zone` (the host) and `topology.kubernetes.io/region` (the host's `region`); the automatic ones win a clash.
- **`network.nameservers`:** `[primary, secondary]` of the cluster file's `dns.resolvers`, else the project file's `dns.default.cluster`, else Quad9's. A tier gives both addresses or none; a `dns.resolvers` with one fails a precondition on `output.cluster`. The project file's `dns.default.host` and a host file's `dns` are for Ansible, and don't reach a cluster.
- **`trust_roots`:** each path is read from the folder of `autark8s.yaml`. Only the `CERTIFICATE` blocks are kept, rewrapped at 64 characters, so text around them and Windows line ends are dropped. A file fails a precondition on `output.trust_roots`, naming it, when it is missing, its path is absolute or has a `..` part, it is not text, or it holds no block, a block of another type, a BEGIN line that is not whole, or a block that is not whole or not base64: the `trust-roots` check's rules. A symlink is followed, since OpenTofu cannot resolve one; only the check refuses one that leaves the project.
- **Defaults:** `preallocate_memory` comes from the host and is `true` when the host leaves it out, MACs are lower-cased, and a data disk uses its VM's storage pool unless it names one.

## How it fails

- Each rule is a precondition. The two across clusters are on `output.cluster`; the two on the `hosts` list are on `output.hosts`, which the per-host resources read; the rest are on `output.vms`. A broken rule fails the plan, with a message naming the VM or host at fault.
- Every lookup that bad input could break is wrapped in `try()`. Bad input then fails a precondition, instead of an evaluation error somewhere else.

## Tests

- `tests/unit.tftest.hcl`: `valid` checks the derived values. Each other fixture in `tests/fixtures/` breaks one rule, and must fail on that rule's own precondition.
- `tests/real.tftest.hcl`: plans the clusters `ci`, `observability` and `production` from `fixture-projects/forgejo/topology/`; a second run on `observability` checks its public routes.
- Both run in `autark8s check`, as the `tofu-test` check.

## Known gaps

The module doesn't yet check:

- that data-disk names fit a virtio serial (20 characters);
- that clusters sharing a host fit its memory and exclusive cores together. It checks one cluster at a time.
