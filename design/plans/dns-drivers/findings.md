# DNS drivers: findings

Facts looked up or tried for iteration 3's spike 3, each with where it came from.

## Spike 3 (2026-12-19)

### external-dns's v0.1 ownership TXT, at the pinned chart

v0.1's external-dns (the platform's `controllers/external-dns`, chart 1.24.0, app 0.24.0) sets `txtOwnerId: <cluster>` and no `txtPrefix`, and no `--txt-wildcard-replacement`. What it writes follows from the TXT registry's name mapper (`registry/mapper/mapper.go`, `ToTXTName`): when the prefix and suffix hold no `%{record_type}`, the mapper prepends `<type>-` to the name's first label. So:

- A record `api.ci.example.com` → a TXT named `a-api.ci.example.com`; AAAA → `aaaa-<name>`; CNAME → `cname-<name>`; the apex `ci.example.com` → `a-ci.example.com`. It writes only the `<type>-<name>` form, never a bare `<name>` TXT (the bare form is read only, for records made before v0.12.0).
- The value is `heritage=external-dns,external-dns/owner=<cluster>,external-dns/resource=<source>`, the owner `external-dns/owner` being the `txtOwnerId`.
- A wildcard `*.apps.ci.example.com` maps to `a-*.apps.ci.example.com`: v0.1 sets no replacement. BIND takes the name: iteration 3's bridge proof saw v0.1's external-dns write `a-*.apps.live.adi-main.test.` beside the wildcard's A record. ADI refuses that name in a change, in every driver: sync could not delete it. Whether Azure DNS and Route 53 take the name is not tried.

Source: external-dns at the tag for chart 1.24.0 (app 0.24.0), `registry/mapper/mapper.go` and `registry/txt/registry.go`, fetched from the pinned chart; the platform's `kubernetes/controllers/external-dns/instance/helmrelease.yaml` and `provider/azure-dns/helmrelease-patch.yaml`.

### A `removed` block needs the provider configured, tried

With OpenTofu 1.13.11 and `hashicorp/azurerm` 4.0.0, a root holding only `removed { from = azurerm_dns_zone.cluster; lifecycle { destroy = false } }`:

- With the resource absent from state, `tofu plan` says "No changes", with no `provider` block at all.
- With the resource in state and no `provider` block, `tofu plan` fails: "The attribute `subscription_id` is required, but no definition was found". With a `provider "azurerm"` block, it configures the provider and reaches for credentials (it fell back to the Azure CLI).

So the forget is not a state-only operation: OpenTofu configures the provider to read the resource it is about to forget. The consequence for F: `dns-removed.tf` must keep `dns.tf`'s `provider` and `sops_file` blocks, and `dns.sops.yaml` must stay, until a plan holds no forget for the file's addresses.

Source: a scratch root under `.scratch/removed-test` in this worktree, OpenTofu 1.13.11.

### The name-server forms match, by the drivers

Azure DNS and Route 53 both return a zone's name servers as FQDNs with a trailing dot, the same form the zone's `name_servers` attribute carries when `dns.tf` copies it into its NS delegation:

- Azure: `ns1-01.azure-dns.com.` and its three sisters, as `azurerm_dns_zone.name_servers` gives them and the driver's `zone-get` passes them through (`adi/drivers/azure/zones.go`, `describe`).
- Route 53: `ns-<n>.awsdns-<m>.<tld>.`, as `aws_route53_zone.name_servers` gives them and the driver's `zone-get` passes them through (`adi/drivers/route53/zones.go`, `describe`).

Both `dns.tf`'s NS delegation and the driver's name servers come from the provider's own `name_servers`, so the marking comparison (sorted values, TTL ignored) matches directly, and an unmarked NS set equal to the zone's name servers is marked.

Source: the Azure and Route 53 drivers' fixtures (`adi/drivers/azure/cloud_test.go`, `adi/drivers/route53/cloud_test.go`) and their `zones.go`.

### `tofu state rm` needs no provider, tried

With OpenTofu 1.13.11, a local state holding `azurerm_dns_zone.cluster`, `azurerm_dns_a_record.app` with two `for_each` instances and a `terraform_data`, a `dns.tf` with a `provider "azurerm"` block, no `tofu init`, the provider not installed and no credentials:

- `tofu state list` lists every instance.
- `tofu state rm -dry-run azurerm_dns_zone.cluster azurerm_dns_a_record.app` prints `Would remove` for the zone and both record instances, and changes nothing.
- `tofu state rm` with the same addresses removes the three instances and leaves the `terraform_data`. With a local state it writes `terraform.tfstate.<time>.backup` beside it.
- An address the state doesn't hold, given beside one it holds, is skipped: the command removes the one it holds and exits 0. Given alone, with nothing to match, it fails: "Invalid target address. No matching objects found". The takeover gives only addresses `tofu state pull` shows the state holds.
- `tofu state pull` gives each instance's `attributes.id` with no provider. `tofu show -json` does not: it fails with "Failed to load plugin schemas" when the provider isn't installed.
- The state commands parse the root's configuration: a syntax error in any `.tf` file fails them.

- With the state encrypted as autark8s's roots encrypt it (`TF_ENCRYPTION`, `pbkdf2` and `aes_gcm`), `tofu state pull` prints the state decrypted, and the backup `state rm` writes beside a local state stays encrypted.
- An orphaned `data` source, in the state with no block left, is dropped by the next plan with no change listed: the takeover leaves `data` sources out.

Not tried: a remote state backend, which needs `tofu init` and the backend's own credentials.

Source: a scratch root outside the repository, OpenTofu 1.13.11.
