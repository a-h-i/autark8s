# Cluster roots

One folder per cluster: the OpenTofu root that builds it. A root is thin. The work is in the modules under `tofu/modules/`.

| File                | Holds                                                                                                                                                                                                                                                                     |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `versions.tf`       | The S3 backend (bucket, endpoint, region and the state's key) and the pinned providers                                                                                                                                                                                    |
| `providers.tf`      | The cluster's name, and one libvirt provider per host in the `hosts` list of `topology/clusters/<cluster>.yaml`, with the URI from each host's file                                                                                                                       |
| `main.tf`           | The `cluster` module once, and the `cluster-host` module once per host that runs VMs                                                                                                                                                                                      |
| `dns.tf`            | The root's DNS: a DNS provider and one record set per name and type of the `cluster` module's `dns_records` output, in a zone that exists. `ci` and `observability` use AWS Route 53 (`dns_zone_id`), `example-forgejo` Azure DNS (`dns_zone_name`, `dns_resource_group`) |
| `outputs.tf`        | The API endpoint, the node addresses, the Image Factory schematic and installer image, and the DNS records                                                                                                                                                                |
| `state.sops.yaml`   | The passphrase that encrypts the state and plans: made by `autark8s-tofu-state-init <cluster>`                                                                                                                                                                             |
| `backend.sops.yaml` | The S3 credentials of the state bucket: written by hand                                                                                                                                                                                                                   |

The two `*.sops.yaml` files are not in the repo until you make them: [docs/getting-started.md](../../docs/getting-started.md) says how. [design/secrets.md](../../design/secrets.md) says how state is encrypted.

## Running a root

Run every command through the wrapper, which supplies the state's encryption, the bucket's credentials, a short-lived Talos client certificate and the build folder for the config ISOs:

```
autark8s-tofu <cluster> init
autark8s-tofu <cluster> plan
autark8s-tofu <cluster> apply
```

Anything after the cluster's name goes to `tofu`. `dns.tf` reads its DNS provider's credentials from the root's `dns.sops.yaml`, never from the state bucket's keys ([docs/getting-started.md](../../docs/getting-started.md) has the IAM permissions).

## Adding a cluster's root

1. Describe the cluster in `topology/clusters/<cluster>.yaml`.
2. Copy another root: `cp -r tofu/clusters/ci tofu/clusters/<cluster>`, without its `state.sops.yaml`, `backend.sops.yaml` and `dns.sops.yaml`.
3. Change the cluster's name in `providers.tf` (`local.cluster`) and the state's key in `versions.tf` (`<cluster>/terraform.tfstate`), and the name in the header comment and the `build_dir` description in `main.tf`.
4. Make the state passphrase: `autark8s-tofu-state-init <cluster>`. Write `backend.sops.yaml` if the bucket needs credentials, and `dns.sops.yaml` with the Route 53 credentials.

`mise run check` runs `tofu validate` on every root in this folder. It uses `init -backend=false`, so it needs neither the bucket nor any secret.

## Providers

The lock file in each root (`.terraform.lock.hcl`) is committed: it pins the providers' checksums. After you change a provider's version, run `tofu init -backend=false` in the root, and `tofu providers lock` with the platforms your team uses (`-platform=linux_amd64`, `-platform=darwin_arm64`, and so on), and commit the file.
