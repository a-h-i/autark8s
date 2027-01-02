# OpenTofu

A project's `tofu/clusters/` holds one folder per cluster: the [OpenTofu root](../concepts/opentofu-roots-and-state.md) that builds it. A root is thin. The work is in the platform's modules, which the root takes by version.

## Making a cluster's root

`autark8s cluster add` writes the root with the rest of the cluster, and its state passphrase in `state.sops.yaml`. Any S3-compatible store keeps the state:

```sh
autark8s cluster add <cluster> --host <host> --api-hostname <name> \
  --state-s3-bucket <bucket> --state-s3-endpoint <https URL> --state-s3-region <region>
```

The first cluster's bucket becomes the project's default, `state.default.s3` in `autark8s.yaml`; a later cluster without the `--state-s3-*` flags takes it.

| Flag                                                            | Meaning                                                                                                                                                                                                                                                  |
| --------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `--modules`                                                     | Where the platform's modules are, by default the CLI's own release: the `oci://` address of the module package, with `?tag=@AUTARK8S_TAG@` for one release (`autark8s update` moves it), or a folder. An absolute folder is written relative to the root |
| `--state-s3-bucket`, `--state-s3-endpoint`, `--state-s3-region` | This root's state bucket, all three together; without them, the project's default                                                                                                                                                                        |

## What a root holds

| File                  | Holds                                                                                                                                               |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `versions.tf`         | The S3 backend (bucket, endpoint, region and the state's key) and the pinned providers                                                              |
| `providers.tf`        | The cluster's name, and one libvirt provider per host in the `hosts` list of `topology/clusters/<cluster>.yaml`, with the URI from each host's file |
| `main.tf`             | The `cluster` module once, and the `cluster-host` module once per host that runs VMs                                                                |
| `outputs.tf`          | The API endpoint, the node addresses, the Image Factory schematic and installer image, and the DNS records                                          |
| `.terraform.lock.hcl` | The checksums of the pinned providers ([Providers](#providers))                                                                                     |
| `state.sops.yaml`     | The passphrase that encrypts the state and plans, made by `autark8s cluster add`                                                                    |
| `backend.sops.yaml`   | The state bucket's S3 keys, written empty by `autark8s cluster add`; deleted when the store needs none                                              |

- **Commit `state.sops.yaml`.** State and plans are encrypted before they leave your machine, and `cluster add` never replaces the file: a lost passphrase loses the state. [design/secrets.md](../../design/secrets.md) says how state is encrypted.
- **The modules on `ghcr.io` are pinned by digest.** Given `oci://ghcr.io/a-h-i/autark8s/tofu?tag=@AUTARK8S_TAG@`, the command reads the digest the tag names, verifies its cosign signature from the platform's release workflow, and writes each `source` as `oci://ghcr.io/a-h-i/autark8s/tofu//cluster?digest=sha256:…`. OpenTofu then fetches only what was verified, even if the tag is moved later. OpenTofu takes a `?tag=` or a `?digest=`, not both, so the `source` doesn't name the release: the project's other pins do, and `autark8s update` checks that the digest is that release's before it moves it. An absolute `--modules` folder (including `~`, expanded before writing) is written relative to `tofu/clusters/<cluster>`; only a mirror (`oci://`) or a relative folder is written as given, and a mirror's modules are fetched by tag, unverified.
- **`cluster add` refuses a cluster that has any part already.** After the cluster gains a host in `topology/clusters/<cluster>.yaml`, `providers.tf` and `main.tf` pick it up automatically through `for_each`: `providers.tf` builds a `libvirt` provider for each entry in `hosts`, and `main.tf` creates a `cluster-host` module for each listed host that runs VMs.

## The credentials

`autark8s cluster add` writes the file with empty values. Fill it in with the `sops edit` command it prints:

```sh
sops edit tofu/clusters/<cluster>/backend.sops.yaml
```

- **`backend.sops.yaml`:** the `access_key_id` and `secret_access_key` of the state's bucket. Delete the file if your store needs no keys from `autark8s`.
- **The API's name** is the cluster's `api_hostname` in its topology file, by [convention](../../design/ingress.md#5-names) `k8s.<cluster>.<dns.infra.zone>`.

## Running a root

```sh
autark8s cluster sync <cluster>
```

It lists what it will do to the cluster's DNS, the files that follow from the topology with the cluster's Kubernetes CA certificate (`talos/<cluster>/kubernetes-ca.crt`), and its machines. OpenTofu's plan is under `Machines`, in a line for each node and disk; `DELETE` marks what goes, `RESTART` a node that restarts, and `START` a VM that is not running and would run again. Before you agree to start a control plane, read [when to keep it stopped](../troubleshooting/control-plane-vm-stopped.md). A resource of your own has its address there. `--verbose` shows OpenTofu's whole plan first. On your yes, or with `--apply`, it writes DNS, writes the files and applies the OpenTofu plan. Only then does it delete old DNS records. If the apply fails, the files stay written and the old records and their markers stay at the provider.

- **Removing a data disk or a node from the topology deletes its volumes.** So does renaming one or moving a node to another host. A disk moved to another storage pool gets a new volume in place of the old one. Before it asks, the command lists each volume the plan deletes, and each it replaces: the data on a replaced volume doesn't move to the new one.
  - **Each volume in a volume group is overwritten with zeros before it is deleted,** which takes as long as writing all of it. When it can't be, it stays, and the sync fails and says what to do. OpenTofu skips this for a tainted volume, and when the `host` module block is taken out of the root ([talos-vm](../../tofu/modules/talos-vm/README.md#a-volume-is-overwritten-before-it-is-deleted)).
- **A change to a node's Talos config or set of disks** (adding, removing, or moving a disk to another pool) also writes its config ISO again. With `--verbose`, OpenTofu's plan shows `terraform_data.config_iso` replaced for its VM, and counts one more to add and one more to destroy. Writing the ISO updates where a node installs from and restarts nothing.
  - A change to the disks also changes the VM itself, which restarts it.
  - When an ISO can't be written, the sync fails, and no running node gets its change until a sync has written it: the message says what to do ([talos-vm](../../tofu/modules/talos-vm/README.md#when-an-iso-cant-be-written)).
- **Removing a control plane** can break etcd's quorum: the command warns, and doesn't handle the etcd member.
- **A sync [upgrades Kubernetes](../procedures/upgrade-kubernetes.md) first** where only the upgrade keeps the cluster from `kubernetes_version`. An apply upgrades nothing. Within a minor, a sync that changes the machine config of running nodes gives them the file's version at once, and names them before it asks. A node it makes joins on the file's version, and sync names only the answering nodes left behind. What it does in each case is [in the design](../../design/kubernetes-upgrades.md#what-sync-does-with-a-version).

For any other `tofu` command, run it through `cluster tofu`, with tofu's arguments after `--`:

```sh
autark8s cluster tofu <cluster> -- state list
```

Both supply the state's encryption, the bucket's credentials, a short-lived Talos client certificate and the build folder for the config ISOs. `cluster tofu` exits with tofu's own code. They need your age key, the cluster's Talos secrets ([Talos](talos.md)) and `XDG_RUNTIME_DIR` in memory.

`mise run check` runs `tofu validate` on every root. It uses `init -backend=false`, so it needs neither the bucket nor any secret.

## Providers

The lock file in each root (`.terraform.lock.hcl`) is committed: it pins the providers' checksums. `autark8s cluster add` writes it, with the checksums for every platform the providers are built for. `autark8s update` moves the platform's three providers (talos, libvirt and sops) with the modules, in `versions.tf` and in the lock file: the modules take one exact version of each, so leave those to it ([what `update` moves](../runbooks/update-a-project.md#2-the-update)). After you add a provider of your own, or change its version, run `tofu init -backend=false` in the root, and `tofu providers lock` with the platforms your team uses (`-platform=linux_amd64`, `-platform=darwin_arm64`, and so on), and commit the file.

## DNS

A root makes no DNS. The `cluster` module outputs the records the cluster needs, `dns_records`, and `autark8s cluster sync` makes them from `dns` in `autark8s.yaml` ([DNS](dns.md)). A project that states no `dns.infra.provider` makes them at its DNS provider by hand: the dry run prints the API's record, or names `tofu/clusters/<cluster>/dns.tf` when the root keeps one. `cluster sync` refuses when `tofu/clusters/<cluster>/dns.tf` exists alongside `dns.infra.provider`: remove `dns.tf`'s resources and data sources (`data.<type>.<name>`) from OpenTofu state with `autark8s cluster tofu <cluster> -- state rm <address>`, delete `dns.tf`, remove any `dns.tf`-only provider from `versions.tf`, and [re-lock `.terraform.lock.hcl`](#providers) (or unset `dns.infra.provider` to keep `dns.tf`).

> **Note:** Updating from `v0.2` to `v0.3`: move clusters with `dns.tf` beside `dns.infra.provider` (or `DNS_DOMAIN`/`ACME_EMAIL` in `kubernetes/settings/dns-vars.yaml`) off `dns.tf` on `v0.2` using [Move a cluster off `dns.tf`](https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/) before updating. If you keep your own `dns.tf` without `dns.infra.provider`, moving `DNS_DOMAIN` and `ACME_EMAIL` from `kubernetes/settings/dns-vars.yaml` into `autark8s.yaml` lets you keep `dns.tf`.
