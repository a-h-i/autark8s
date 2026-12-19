# Moving a cluster off `dns.tf`

- **The goal:** a cluster's DNS is made by `autark8s cluster sync`, with no `dns.tf` in its OpenTofu root and no zone recreated.
- **Triggered by:** updating to v0.2.0, which writes `dns-removed.tf` in place of `dns.tf`. A v0.1 project's clusters each hold a `dns.tf` that made their DNS.

`dns.tf` came in two shapes: the one an earlier `cluster add --dns` wrote, which makes the API's record in a zone that exists, and an adopter's own, which makes the cluster's zone, its delegation, app zones and their grants. `autark8s update` turns both into `dns-removed.tf`, a set of `removed` blocks that forget the resources when the first `cluster sync` applies its plan; until then they stay at the provider as they are.

## 1. Update, then state DNS

1. **Run `autark8s update`** to v0.2.0. It writes each cluster's `tofu/clusters/<cluster>/dns-removed.tf`, deletes its `dns.tf`, and keeps `dns.sops.yaml`, whose credentials the forget still needs.
   - It stops, naming the file, when another file of a root, or a `*.tfvars`, still names what `dns.tf` declared. Remove the use and run `autark8s update --continue`.
2. **State the project's DNS** in `autark8s.yaml`: `dns.infra` (zone and provider), `dns.providers` and `dns.zones`, as [DNS](../project/dns.md) says. One Azure provider covers one resource group, so an app zone whose parent is in another resource group gets a provider of its own.
3. **State each cluster's part** in `topology/clusters/<cluster>.yaml`: its `dns.app_zones` and `dns.writers`.

## 2. The drivers and their credentials

1. **Pin each provider's driver** in `mise.toml` and run `mise install`.
2. **(person)** Make the credentials the drivers write with:
   - the admin's, `dns/<provider>.sops.yaml`, and
   - each cluster's writer, `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`:

   ```sh
   autark8s secret new dns/main.sops.yaml tenant_id client_id client_secret
   autark8s secret new --k8s-secret external-dns/dns-main kubernetes/ci/controllers/dns-main.sops.yaml tenant_id client_id client_secret
   ```

   For Azure, `subscription_id` and `resource_group` are the driver's settings, not credentials: state them in `dns.providers.main.settings` in `autark8s.yaml`.

3. **Remove v0.1's external-dns and DNS-01 entries** from the cluster's own `kustomization.yaml` files: the writer file is what sync needs, and it refuses the components a cluster with `dns.providers` doesn't take.

## 3. The takeover, one cluster at a time

1. **Take over each cluster before changing its control planes:** between the update and this step the records are nobody's, so a moved control plane's address isn't followed. The parent is read only until the child is delegated: sync imports the cluster's records from the parent into its zone while the parent has no delegation for it, then writes the delegation. Don't hand-edit the parent zone in between.

   ```sh
   autark8s cluster sync ci
   ```

   The dry run shows the takeover: the records it marks as the cluster's, the records it copies from the parent and their ownership records, the delegation, and the resources OpenTofu forgets. It never makes a zone where one exists, and it refuses a plan that deletes a DNS resource.

2. **Apply it:**

   ```sh
   autark8s cluster sync ci --apply
   ```

   OpenTofu forgets the `dns.tf` resources; the zones keep their IDs and name servers. The second run changes nothing.

3. **The bridge owns the zone from then on.** Once the delegation is written, sync reads the parent no more and reports its stale records under the child as left behind. After the merge that removes v0.1's external-dns, the bridge re-creates the records from the cluster's sources; a change or deletion the old external-dns made in the parent after the delegation is ignored.

4. **The leftovers go by themselves.** `cluster sync` deletes `dns-removed.tf` once a plan holds no forget for it, and says to delete `dns.sops.yaml` if nothing else uses it. v0.1's TXT records and the parent zone's copies of the records stay.
