# Terraform and OpenTofu providers

What the Talos, libvirt and sops providers and OpenTofu's S3 backend and state encryption do, as far as this repo depends on them. Gathered on 2026-10-25 unless a section says otherwise.

- **siderolabs/talos** v0.12.0 (2026-09-21) adds `talos_machine` and `talos_cluster`. `talos_machine` detects drift on a node only with `client_configuration` kept in the state: with the write-only `client_configuration_wo`, its Read doesn't reach the node (V (code): https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L501-L514). `talos_machine_configuration_apply` has a no-op Read, so it never sees drift. V: https://github.com/siderolabs/terraform-provider-talos/releases
- **Ephemeral resources:** ephemeral values can only flow into write-only arguments. They can't feed `libvirt_cloudinit_disk.user_data`, so the machine config ends up in state. V: https://developer.hashicorp.com/terraform/language/block/ephemeral
- **Talos secrets field names:** the talosctl secrets bundle and the provider name things differently (`crt`/`cert`, `k8saggregator`/`k8s_aggregator`, `bootstraptoken`/`bootstrap_token`, `secretboxencryptionsecret`/`secretbox_encryption_secret`). V: https://github.com/siderolabs/talos/blob/main/pkg/machinery/config/generate/secrets/secrets.go
- **dmacvicar/libvirt** v0.9.9 (2026-08-30). V: https://github.com/dmacvicar/terraform-provider-libvirt
  - v0.9 is a rewrite.
  - It supports `qemu+ssh`, UEFI/Secure Boot fields, swtpm, cloud-init ISOs (always labelled `cidata`), bridges, `cpu_tune` (shares, `vcpu_pin`, `emulator_pin`) and `memory_backing` (locked, hugepages).
  - It has no XSLT. There are open UEFI-autoselect bugs (#1333, #1327).
- **carlpett/sops** v1.4.1 has an ephemeral `sops_file`. V
- **OpenTofu state encryption:** key providers include `pbkdf2` (passphrase), cloud KMS, OpenBao and external. V: https://opentofu.org/docs/language/state/encryption/

## S3 backend and locking (checked 2026-11-09)

Read from OpenTofu v1.13.2. Its changes in v1.13.9 (2026-11-05) are bug fixes outside the S3 backend. V: https://github.com/opentofu/opentofu/blob/v1.13.9/CHANGELOG.md

### Pointing it at a non-AWS endpoint

- **Required:** `bucket`, `key` and `region`. `region` can come from `AWS_REGION` or `AWS_DEFAULT_REGION` instead. V: https://opentofu.org/docs/v1.13/language/settings/backends/s3/ and V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/backend.go#L517-L526
- **Endpoint:** `endpoints = { s3 = "https://..." }`, or the `AWS_ENDPOINT_URL_S3` environment variable. The older `endpoint` argument and `AWS_S3_ENDPOINT` are deprecated. V: same page, and V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/backend.go#L1254-L1263
- **Region validation:** unless `skip_region_validation` is set, `region` is checked against the AWS SDK's list of supported regions. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/backend.go#L673-L683
  - So a region such as `fsn1` needs `skip_region_validation = true`. I
- **Flags for APIs without AWS's other services:**
  - `skip_credentials_validation`: skip checking the credentials through the STS API.
  - `skip_requesting_account_id`: "Useful for AWS API implementations that do not have the IAM, STS API, or metadata API."
  - `skip_metadata_api_check`: don't use the EC2 metadata API.
  - V: https://opentofu.org/docs/v1.13/language/settings/backends/s3/
- **`use_path_style`:** sends `https://<HOST>/<BUCKET>` instead of `https://<BUCKET>.<HOST>`. It replaces the deprecated `force_path_style`. V: same page
- **`skip_s3_checksum`:** leaves the checksum out of uploads, "useful for non AWS S3 APIs which do not support checksum validation". V: same page
  - Without it, OpenTofu computes the SHA-256 itself and sends it with each PutObject. The code says this works around an AWS SDK conflict with "many s3 compatible services". V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/client.go#L627-L640
  - Since v1.10.0, the lock object is written with the same checksum settings as the state. Before that fix, a Hetzner bucket failed to lock with `XAmzContentSHA256Mismatch` unless `skip_s3_checksum` was set. The fix was "tested against the setup provided in the submitted issue", a Hetzner bucket with `skip_s3_checksum` commented out. V: https://github.com/opentofu/opentofu/issues/2605 and https://github.com/opentofu/opentofu/pull/2606
- **`encrypt`:** server-side encryption. On its own it sends `x-amz-server-side-encryption: AES256`. With `sse_customer_key` it sends SSE-C headers instead; with `kms_key_id`, SSE-KMS. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/client.go#L642-L656
- **Permissions:** `s3:ListBucket` on the bucket, and `s3:GetObject`, `s3:PutObject` and `s3:DeleteObject` on the state key. V: https://opentofu.org/docs/v1.13/language/settings/backends/s3/
  - With `use_lockfile`, the same three on the lock file, `<key>.tflock`: the docs don't list them. I: from the lock code below

### Credentials

- **The docs recommend** a backend block with only `region`, `bucket` and `key`, and the credentials in the standard AWS CLI files or environment. V: same page
- **Environment variables:** `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. The backend reads the environment through the AWS SDK. V: same page, and V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/backend.go#L756-L758
- **Profiles:** `profile`, or `AWS_PROFILE`, names a profile in `~/.aws/credentials` or `~/.aws/config`. `shared_credentials_files` and `shared_config_files` (or `AWS_SHARED_CREDENTIALS_FILE` and `AWS_SHARED_CONFIG_FILE`) change those paths. V: same page
- **Inline `access_key` and `secret_key`:** "an absolute last resort … we do not recommend using them in any situation". V: same page
- **`-backend-config`:** any setting passed this way to `tofu init` is saved to disk in a tracking file under `.terraform`. V: same page

### Locking with `use_lockfile`

- **Since OpenTofu v1.10.0:** "The `s3` backend can now implement locking without DynamoDB." V: https://github.com/opentofu/opentofu/blob/v1.10.0/CHANGELOG.md
- **How it locks:** a PutObject of `<key>.tflock` with `If-None-Match: *`. If the PutObject fails, OpenTofu reads the existing lock file and reports the lock error with its contents. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/client.go#L313-L350 and https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/client.go#L609-L611
- **How it unlocks:** it reads the lock file, checks its ID matches the lock it holds, then deletes it with a plain DeleteObject. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/client.go#L524-L554
- **What the lock file holds:** the lock info as plain JSON. State encryption doesn't apply to it. V (code): same lines as "How it locks"
- **The lock depends on the server:** the maintainer's issue for the checksum fix says the lock works "obviously, if the s3 3rd party provider supports conditional writes HTTP headers". The docs don't discuss third-party servers. V: https://github.com/opentofu/opentofu/issues/2605
  - A server that ignores `If-None-Match` lets a second writer overwrite the lock file and proceed. The first writer then fails to unlock, because the IDs no longer match. I: from the code above
- **No DynamoDB needed:** without `dynamodb_table`, OpenTofu makes no DynamoDB calls. With both set, it takes the S3 lock first, then the DynamoDB lock. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/backend/remote-state/s3/client.go#L252-L277
  - Neither mechanism is deprecated, and the OpenTofu team has "no plans to deprecate either option". V: https://opentofu.org/docs/v1.13/language/settings/backends/s3/
- **Versioning:** the docs "highly recommend" bucket versioning for state recovery. With `use_lockfile`, each lock and unlock adds versions of the lock object, so they advise a lifecycle rule limiting old versions. V: same page
- **Workspaces:** each workspace's lock file sits next to its state object. V: same page

### State encryption with a remote backend

- **Backends are covered:** OpenTofu encrypts state and plan files "both for local storage and when using a backend". V: https://opentofu.org/docs/v1.13/language/state/encryption/
- **Config sources:** the `encryption` block in code and `TF_ENCRYPTION` are merged, the environment overriding code. V: same page
- **Names are part of the data:** the encrypted state holds metadata naming its key provider and method. Renaming either needs a `fallback` block, or `encrypted_metadata_alias` on the key provider. V: same page
- **`fallback`:** if reading with the current method fails, OpenTofu tries the fallback; it always writes with the current method. Changing a passphrase uses it too. V: same page
- **Unencrypted state:** OpenTofu refuses to read plain-text state once encryption is on. The `unencrypted` method, as a fallback, is the migration path from it. V: same page
- **Moving local state to a backend:** `tofu init` reads the local state and writes it to the new backend with the same encryption configuration. So state encrypted locally moves to S3 still encrypted, with the same key and no `fallback`. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/command/meta_backend.go#L962-L1023
  - After moving it, OpenTofu empties the local state. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/command/meta_backend.go#L1026-L1054
  - If both the local and the backend state are non-empty, OpenTofu asks before overwriting. To show both, it writes them decrypted into a temporary directory under the OS temp dir, and deletes the directory afterwards. V (code): https://github.com/opentofu/opentofu/blob/v1.13.2/internal/command/meta_backend_migrate.go#L487-L510
- **What it doesn't protect against:** losing or corrupting the state, or a replay of an older state or plan. V: https://opentofu.org/docs/v1.13/language/state/encryption/

## libvirt, Talos and OpenTofu behaviour

Checked on 2026-10-31 with OpenTofu 1.13.2, `dmacvicar/libvirt` 0.9.9 and `siderolabs/talos` 0.12.0, on Fedora 44 with libvirt 12.0.

- **libvirt: no default domain features.** The provider writes only the `features` you set. A q35 domain without `features.acpi` booted with "ACPI: Failed to initialize tables", and the guest saw neither its virtio NIC nor the guest-agent channel. Set `features = { acpi = true, apic = {} }`. V: observed on a workstation
- **libvirt: ISO volumes report format `iso`.** Declaring `target.format.type = "raw"` for an uploaded ISO fails with "Provider produced inconsistent result after apply". V: observed on a workstation
- **libvirt: cpusets come back canonical.** libvirt stores `0,1,2,3` as `0-3`, and the provider then reports an inconsistent result. Pass the canonical form. V: observed on a workstation
- **libvirt: a serial `pty` source needs `path`.** Leave `source` out and libvirt allocates the pty. V: provider schema (`devices.serials.source.pty.path`)
- **libvirt: local uploads.** `create.content.url` takes a local path or `file://` URL as well as HTTP. V: https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/docs/resources/volume.md
- **talos: `talos_cluster` waits for Talos's pre-boot checks.** These include "etcd members to be control plane nodes", which compares every etcd member address with `control_plane_nodes`. An etcd member that also advertises another address in `advertisedSubnets` fails it. V (code): https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go
- **talos: the ephemeral `talos_cluster_kubeconfig`** signs an admin kubeconfig from `machine_secrets` locally, with `crt_ttl`. It needs no running cluster. V: provider schema
- **libvirt: an in-place domain update restarts the VM.** Changing only `destroy` on a running `libvirt_domain` showed "updated in-place" in the plan, but both VMs shut down and booted again: new libvirt IDs, and a fresh kernel log. Talos cordoned the nodes for the shutdown and uncordoned them after boot. Treat any domain change in a plan as a VM restart. V: observed on a workstation, 2026-11-01
- **libvirt: `destroy.shutdown.timeout`** (experimental) asks the guest to shut down and waits up to that many seconds, 30 by default. A guest still running then fails the delete with `Timeout Waiting for Domain Shutdown` and stays running; an update forces it off instead. V (code): https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/internal/provider/domain_resource.go Without `destroy.shutdown`, a replace powers the VM off hard: on a workstation, XFS had to replay its log, and a write not yet flushed was lost. V: provider schema; observed on a workstation
- **QEMU: a VM's process holds more than its guest's memory.** With each guest's memory in use, the `qemu-kvm` processes on a host held 0.93 GiB beyond a 4 GiB guest, 1.43 GiB beyond 32 GiB, and 1.93 GiB beyond 84 GiB. A host's reserve must cover it. V: observed on a host, 2026-11-12 (each process's RSS, and the kernel's OOM report)
- **QEMU: locked memory keeps every stack resident in full.** `<locked/>` becomes `-overcommit mem-lock=on`, which is `mlockall(MCL_CURRENT | MCL_FUTURE)`, so each mapping is filled when it is made. V (code): https://github.com/qemu/qemu/blob/v10.1.0/os-posix.c#L330 A coroutine stack is 1 MiB, one for each disk request in flight; finished ones are pooled, and each virtio-blk disk raises the pool's maximum by its queues × queue size ÷ 2, with one queue per vCPU and 256 a queue by default. V (code): https://github.com/qemu/qemu/blob/v10.1.0/include/qemu/coroutine_int.h#L36 and https://github.com/qemu/qemu/blob/v10.1.0/hw/block/virtio-blk.c#L1784 On a host, a 40-vCPU VM's process held 5.9 GiB beyond its 84 GiB guest when the kernel killed it; 2.8 GiB came within two minutes, while one disk had 437 requests in flight on average. In the processes running afterwards every 1,024 kB mapping was resident and locked in full (489 and 990 of them), each 8 MiB thread stack too, and the heap held 36 MiB. V: observed on a host (QEMU 10.1.0, libvirt 12.5.0), 2026-12-09 (the kernel's OOM report, `libvirt_domain_memory_stats_rss_bytes`, each process's `smaps`)
- **libvirt: `<allocation mode='immediate'/>` preallocates the guest's memory** without a lock. V (code): https://github.com/libvirt/libvirt/blob/v12.5.0/src/qemu/qemu_command.c#L3195 libvirt 12.5.0 emits only `mem-lock=on` or `off`, never QEMU's `on-fault`. V (code): https://github.com/libvirt/libvirt/blob/v12.5.0/src/qemu/qemu_command.c#L7641 The provider's attribute is `memory_backing.memory_allocation.mode`. V: provider schema
- **OpenTofu: a provider with `for_each` passes into a module one instance at a time.** `providers = { libvirt = libvirt.host[each.key] }` on a module call works; passing the whole set (`libvirt.host = libvirt.host`, with `configuration_aliases` in the module) fails `tofu validate`: "Passing a collection of provider instances into a child module is not allowed." V: observed with OpenTofu 1.13.2, 2026-11-19
- **OpenTofu: `tofu test` can't mock a provider with `for_each`.** `mock_provider "libvirt" { alias = "host" }` against `provider "libvirt" { alias = "host", for_each = ... }` fails every run with "Provider instance not present". Test the per-host resources in a module that takes one plain provider. V: observed with OpenTofu 1.13.2, 2026-11-19
- **libvirt network, `open` mode:** it adds no firewall rules. V: https://libvirt.org/formatnetwork.html and V (code): https://gitlab.com/libvirt/libvirt/-/blob/v10.10.0/src/network/bridge_driver_linux.c#L397-L400 On a host, `nft list tables` shows only the host's own table, and the bridge has its address and MTU (1400). V: observed on two hosts (libvirt 12.5.0), 2026-11-21
- **libvirt network without DNS and DHCP:** dnsmasq doesn't start. V (code): https://gitlab.com/libvirt/libvirt/-/blob/v10.10.0/src/network/bridge_driver.c#L1520-L1534 No dnsmasq runs on the hosts. V: observed on the same two hosts (libvirt 12.5.0), 2026-11-21
- **libvirt network autostart:** `virtnetworkd` autostarts its networks before it serves a call, so a VM attached through the network waits for it once `virtnetworkd.socket` is enabled. V (code): https://gitlab.com/libvirt/libvirt/-/blob/v10.10.0/src/network/bridge_driver.c#L697-L702 After a restart of each host, the network is active, the bridge has its address and every VM runs with one tap on each bridge, with no extra step; `tofu plan -detailed-exitcode` then exits 0. V: observed on the same hosts (libvirt 12.5.0), 2026-11-21
- **libvirt: `libvirt_network` attributes:** `name`, `autostart`, `bridge.{name,stp}`, `dns.enable`, `forward.mode`, `ips[].{address,prefix}` and `mtu.size`. V: https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/docs/resources/network.md
- **libvirt: every `libvirt_network` attribute but `autostart` forces a replacement.** I: a replaced network leaves the attached VMs' taps off its new bridge until they restart. V (code): https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/internal/provider/network_resource.go#L46-L70
- **libvirt: a `libvirt_domain` update** stops the guest (ACPI shutdown, 30 s by default, then forced off). Only `name` and `type` replace the domain. V (code): https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/internal/provider/domain_resource.go#L533-L556 and https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/internal/codegen/policy/field_policy.go#L82-L100

### A volume's content, and the VM that reads it (checked 2026-12-24)

Provider 0.9.9, OpenTofu 1.13.12, libvirt 12.5.0 and 12.6.0. **L** was run, with a Talos v1.14.7 VM where a VM is named.

- **The provider can't change a volume's content in place:** a volume's update always fails (`volume_resource.go:473`), so a change replaces it. A running VM keeps the old file open, and a node that is reset reads the old one. L; V (code): https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/internal/provider/volume_resource.go
- **`virsh vol-upload` into the same volume reaches a running VM** with no restart: the file keeps its inode, owner and SELinux label. `virsh change-media --update` and `update-device` with the same volume report success, and QEMU does not open the file again. L
- **`vol-upload` ends with 0 for input that ended early,** with the new start and the old end in the volume. It makes a volume that is too small larger, and it does not flush the file to the disk. L; the flush by reading `src/util/virfdstream.c`
- **A volume made with `capacity` and no `create`** shows no change in the next plan, before and after it is filled. L
- **A new volume in a folder pool is root's until a VM is started with it,** then `qemu`'s, and stays so after the VM stops when the drive is read-only. L, on Fedora and on an AlmaLinux 10 host our playbook set up
- **`virsh domstate` ends with 1 both for a VM that is not there and for a failed lookup.** L
- **`virsh` ignores `knownhosts` in the URI,** where the provider honours it. The provider takes `~` from `$HOME`, `ssh` from the password file. L; V (code): https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/internal/libvirt/dialers/factory.go
- **For `qemu+ssh` the provider reads no `ssh_config`:** its Go client dials the URI's host and port, as the URI's or the current user, with the agent in `SSH_AUTH_SOCK`, the first default key in `~/.ssh` and `~/.ssh/known_hosts`. V (code): https://github.com/dmacvicar/terraform-provider-libvirt/blob/v0.9.9/internal/libvirt/dialers/factory.go and https://github.com/digitalocean/go-libvirt/blob/1a83157e1858/socket/dialers/gossh.go
- **With `ForkAfterAuthentication yes` in its `ssh_config`, `ssh` ends with 0** also when the remote command fails. L, OpenSSH 9.9
- **Bash reads its rc files when `sshd` starts it,** also for `bash -c`, and AlmaLinux's `/etc/bashrc` fails under `set -u`. `--norc` stops it. L
- **OpenTofu hides a provisioner's output** when its environment holds a sensitive value. When the step fails, its error still shows the whole command and then the output. L, OpenTofu 1.13.12

## Forgetting resources

Checked on 2026-12-19 with OpenTofu 1.13.11.

- **A `removed` block needs the provider configured.** With `hashicorp/azurerm` 4.0.0 and a root holding only `removed { from = azurerm_dns_zone.cluster; lifecycle { destroy = false } }`: with the resource absent from state, `tofu plan` says "No changes" with no `provider` block at all. With the resource in state and no `provider` block, it fails: "The attribute `subscription_id` is required, but no definition was found". With a `provider "azurerm"` block it configures the provider and reaches for credentials (it fell back to the Azure CLI). So forgetting by `removed` is not a state-only operation: the file's `provider` block and its credentials must stay until a plan holds no forget. L: a scratch root
- **`tofu state rm` needs no provider and no credentials.** Tried on a local state holding `azurerm_dns_zone.cluster`, `azurerm_dns_a_record.app` with two `for_each` instances and a `terraform_data`, with a `provider "azurerm"` block, no `tofu init` and the provider not installed. L: a scratch root
  - `tofu state list` lists every instance. `tofu state rm -dry-run <addresses>` prints `Would remove` for each and changes nothing.
  - `tofu state rm` removes all instances of an address and leaves the other resources. With a local state it writes `terraform.tfstate.<time>.backup` beside it.
  - An address the state doesn't hold, given beside one it holds, is skipped and the command exits 0. Given alone, it fails: "Invalid target address. No matching objects found".
  - `tofu state pull` gives each instance's `attributes.id` with no provider. `tofu show -json` fails with "Failed to load plugin schemas" when the provider isn't installed.
  - The state commands parse the root's configuration: a syntax error in any `.tf` file fails them.
  - With the state encrypted by `TF_ENCRYPTION` (`pbkdf2`, `aes_gcm`), `tofu state pull` prints it decrypted and the backup beside a local state stays encrypted.
  - An orphaned `data` source, in the state with no block left, is dropped by the next plan with no change listed.
  - Not tried: a remote state backend, which needs `tofu init` and the backend's credentials.
- **`tofu init` needs each provider the state names,** a data source's too. Checked on 2026-12-24 with OpenTofu 1.13.12. L: scratch roots with `hashicorp/local` and `hashicorp/null`
  - With the provider out of `versions.tf` and the lock, and a resource or only a data source of it in the state, `tofu init` locks its newest version. So it does when a `.tf` file still uses the provider and `versions.tf` doesn't state it.
  - `tofu plan` with a resource in the state that no file declares, and its provider's configuration gone, run with no network: `hashicorp/azurerm` 5.15.0 fails for want of `features`; `hashicorp/aws` 6.74.0 fails unless the environment holds credentials; a resource of an aliased configuration fails with "Provider configuration not present" for both, credentials or not. A data source in the same place plans with no changes, aliased or not.
  - With nothing of it in the state or the configuration, `tofu init` takes its entry out of the lock.
  - `tofu state rm` takes a data source's address, `data.<type>.<name>`, beside resources'.
- **Deleting a file's resources while the state holds them destroys what they made.** Checked with a `terraform_data` resource. L: a scratch root
