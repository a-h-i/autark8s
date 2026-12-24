# Moving a cluster off `dns.tf`

- **The goal:** a cluster's DNS is made by `autark8s cluster sync`, with no `dns.tf` in its OpenTofu root, no provider only it used, and no zone recreated.
- **Triggered by:** stating `dns.infra.provider` in `autark8s.yaml`, with `dns.providers`, for a project whose clusters each hold a `dns.tf` that made their DNS, as a v0.1 project's do. Without `dns.infra.provider` sync takes nothing over, whatever app zones the project states: it keeps `dns.tf` and its state, and says so in one line.

`dns.tf` comes in two shapes: the one an earlier `cluster add --dns` wrote, which makes the API's record in a zone that exists, and an adopter's own, which makes the cluster's zone, its delegation, app zones and their grants. Either way, the first `cluster sync` after the project states `dns.infra.provider` takes the cluster off it: what `dns.tf` made stays at the provider, as it is. From then on sync writes the records and delegations the stated DNS names, and the bridge's external-dns the routes' records; the rest of what `dns.tf` made is nobody's, as [What nobody owns afterwards](#what-nobody-owns-afterwards) says.

No real project has run these steps yet; the live tests at Azure and Route 53 run step 3's commands on a root OpenTofu made.

## 1. State DNS

1. **State the project's DNS** in `autark8s.yaml`: `dns.infra` (zone and provider), `dns.providers` and `dns.zones`, as [DNS](../project/dns.md) says. One Azure provider covers one resource group, so an app zone whose parent is in another resource group gets a provider of its own.
2. **State each cluster's part** in `topology/clusters/<cluster>.yaml`: its `dns.app_zones` and `dns.writers`.
3. **Move `DNS_DOMAIN` and `ACME_EMAIL` into `autark8s.yaml`,** by hand, in one change and in the order of the [v0.2.0 release note](../releases/v0.2.0.md): add `dns.infra.zone` with the value of `DNS_DOMAIN` and `dns.acme_email` with the value of `ACME_EMAIL`; remove both from `kubernetes/settings/dns-vars.yaml`, keeping `AWS_REGION` while a cluster lists v0.1's Route 53 entries; run `autark8s cluster sync <cluster> --files-only` for every cluster; commit all of it together. The dry run in [section 3](#3-take-each-cluster-over) stops while `dns-vars.yaml` sets either.

## 2. The drivers and their credentials

1. **Pin each provider's driver** in `mise.toml` and run `mise install`.
2. Make the credentials the drivers write with:
   - the admin's, `dns/<provider>.sops.yaml`, and
   - each cluster's writer, `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`, except for a cluster that still runs v0.1's external-dns, which gets its writer in [step 5](#3-take-each-cluster-over): sync refuses a writer file beside v0.1's entries:

   ```sh
   autark8s secret new dns/main.sops.yaml tenant_id client_id client_secret
   autark8s secret new --k8s-secret external-dns/dns-main kubernetes/ci/controllers/dns-main.sops.yaml tenant_id client_id client_secret
   ```

   For Azure, `subscription_id` and `resource_group` are the driver's settings, not credentials: state them in `dns.providers.main.settings` in `autark8s.yaml`. Don't reuse `dns.tf`'s `dns.sops.yaml`, which holds `subscription_id`.

3. **A cluster that runs v0.1's external-dns and DNS-01 issuer keeps their entries** in its own `kustomization.yaml` files until [step 5](#3-take-each-cluster-over). The writer file is what sync needs, and sync refuses a cluster that has one and still lists them. `autark8s cluster component add` no longer adds them; the manifests stay through v0.2 and go in v0.3.0.

## 3. Take each cluster over

1. **Look at the dry run:**

   ```sh
   autark8s cluster sync ci
   ```

   Until the takeover, OpenTofu still reads `dns.tf`'s data sources and configures its provider, so `dns.tf`'s own credentials must still work.

   It shows the takeover, and changes nothing:

   - the records it marks as the cluster's: each that exists unmarked with the values the cluster wants;
   - in each zone that holds TXT sets naming the cluster's v0.1 external-dns as their owner, a note of how many, with one example: [step 5](#3-take-each-cluster-over) hands them over;
   - each address it removes from the OpenTofu state, a resource with its provider ID; a data source of `dns.tf` has none to keep;
   - the `aws` and `azurerm` providers it takes out of `tofu/clusters/ci/versions.tf` and `.terraform.lock.hcl`, because nothing else uses them;
   - the deletion of `tofu/clusters/ci/dns.tf`;
   - that OpenTofu's plan comes with the sync after the takeover: the takeover run makes none.

   It stops before it takes anything over, and names what stopped it:
   - a record that exists unmarked holds other values than the cluster wants (it names both): fix the record;
   - another file of the root (`*.tf`, `*.tofu`, `*.tfvars`) uses what `dns.tf` declares, its provider configuration included, or an override file redeclares it (it names the file and line): remove the use; for a provider configuration, move its `provider` block, with what it reads from `dns.tf`, to another file;
   - the root holds `dns.tofu`, a `*.tf.json`, `*.tofu.json` or `*.tfvars.json`, which sync doesn't read (it names the file): merge `dns.tofu` into `dns.tf`, and write a JSON file as HCL;
   - a file of the root doesn't parse (it names the file and line): fix it;
   - a `moved` block in `dns.tf` moves to something `dns.tf` doesn't declare as a `resource`: move the block to another file, or remove it;
   - the state still holds a `moved` block's `from`: apply the move first, with `dns.tf` as it is, `autark8s cluster tofu ci -- apply`;
   - the state holds a resource `dns.tf` doesn't declare whose provider goes with `dns.tf`, such as one whose block you deleted by hand (it names each): only `dns.tf` configures the provider, or no file would name it any more. OpenTofu's plan would fail or lack the provider's settings then. For each resource, one of the two:
     - **You still want OpenTofu to manage it:** put its block in another file of the root, with its provider's configuration: move the `provider` block, with what it reads from `dns.tf`, to that file. The provider then stays.
     - **You don't:** `autark8s cluster tofu ci -- state rm <address>`. OpenTofu no longer knows it: it stays at the provider as it is, and nothing changes or deletes it until you do so by hand.

   Then run it again.

   [What stays](#what-stays) says which other providers sync leaves, without a word in the dry run.

   Sync doesn't read modules: it sees that a module relies on a provider configuration only `dns.tf` declares by the resources the state holds, and not when the module has only data sources or was never applied. Give such a module its provider's configuration in another file of the root first.

2. **Keep the dry run's output:** each address with its ID is what `tofu import` needs to bring a resource back into the state. `dns.tf` comes back from git.

3. **Apply it:**

   ```sh
   autark8s cluster sync ci --apply
   ```

   It makes the DNS changes, removes the addresses from the state with `tofu state rm`, takes the unused providers out, deletes `dns.tf` and writes the files. It makes no OpenTofu plan and applies none. Nothing `dns.tf` made is changed or deleted at its provider: the zones keep their IDs and name servers. Commit the removal of `dns.tf`, with `versions.tf` and `.terraform.lock.hcl`.

   A run that stops partway is finished by running it again. It says what stopped it: another holder of the state's lock (the DNS is adopted and the state unchanged), an interrupt during `tofu state rm` (the state may or may not have changed), a `versions.tf` or lock it couldn't write (the state no longer holds `dns.tf`'s resources, and `dns.tf` is still there), or a `dns.tf` it couldn't delete (the state no longer holds its resources: delete it, then run sync again).

4. **Run sync again for OpenTofu's plan:**

   ```sh
   autark8s cluster sync ci
   ```

   It plans OpenTofu as any sync does, without `dns.tf`. The plan should hold no DNS change; sync refuses one that deletes a DNS resource. Apply it with `--apply` if it shows other changes.

5. **Hand the cluster's external-dns records to the bridge's external-dns,** for each cluster whose v0.1 external-dns made records, in one of two ways, each at its own time. Sync writes and deletes no external-dns ownership record; until this is done, the bridge's external-dns never updates or deletes those records. The merge that removes v0.1's external-dns removes its entries and the DNS-01 issuer's from the cluster's own `kustomization.yaml` files, deletes the credentials files those entries name, adds the cluster's writer file, and holds what sync renders. With those changes made, run `autark8s cluster sync <cluster> --apply` before the merge (`--files-only` where the writer's grants already exist), and commit the generated files and `adi-bridge-tsig.sops.yaml` with them: the `cluster-files` check fails on a pull request without them, and Flux prunes v0.1's external-dns before its replacement exists.

   - **Find them:** the TXT sets in the cluster's zones whose value starts `heritage=external-dns` and holds `external-dns/owner=<cluster>`; Azure keeps the value's quotes. v0.1's external-dns named them `<type>-<name>`, as `a-grafana.ci.infra.example.com` and `a-*.apps.ci.infra.example.com`, unless it set its own `txtPrefix` or `--txt-wildcard-replacement`. Sync's dry run notes how many each zone holds, with one example.
   - **Either, just before the merge that removes v0.1's external-dns, write for each the TXT the bridge's external-dns reads:** `_<type>-owner.<name>`, the type in lower case and `_wildcard` for a leading `*` (`_a-owner.grafana.ci.infra.example.com`, `_a-owner._wildcard.apps.ci.infra.example.com`). Its value is the old TXT's, with `external-dns/owner=<cluster>-<provider>`, for example `heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana`. The text holds no quote characters, as the bridge's external-dns writes it through every driver; a tool that takes a TXT value in quotes, such as Route 53's, gets them around the text, not in it. The bridge's names are fixed: no setting changes them.
   - **Or, once the merge has removed v0.1's external-dns, delete the records and their TXT,** and let the bridge's external-dns make them again. Done before, v0.1's external-dns makes both again, still owned by `<cluster>`. The names don't resolve until the bridge's external-dns makes them.

6. **Delete the old TXT after the merge** that removes v0.1's external-dns, where step 5 wrote the `_<type>-owner.` TXT: each `external-dns/owner=<cluster>` TXT whose record has its `_<type>-owner.` TXT, or whose record is gone. A record v0.1's external-dns made after step 5 gets its `_<type>-owner.` TXT first. Once they are gone, sync's note goes away.

## What nobody owns afterwards

Neither sync nor the bridge's external-dns changes or deletes these; they stay at the provider until you delete them by hand:

- **A record or zone `dns.tf` made that the stated DNS doesn't name.**
- **A role assignment `dns.tf` made:** dropping a writer from `dns.writers` later doesn't revoke it.
- **A record `dns.tf` made at a zone's apex:** the stated DNS names no record there.

## What stays

- **A provider in `versions.tf` and its lock** that sync can't tell is unused: another file of the root names it, or you changed its block. Both providers stay where the root holds a module of your own, or where its `versions.tf` or lock is a link or is shared with another cluster. Once nothing uses a provider, delete its block from `versions.tf` by hand; the next `cluster sync` takes it out of the lock.
- **A data source in the state that no file declares,** when you deleted its block by hand. It needs no provider for a plan, but each `tofu init` locks its provider's newest version until you run `autark8s cluster tofu <cluster> -- state rm data.<type>.<name>`.
- **The zones are not marked as autark8s's:** each run says "exists and autark8s didn't make it" for them. Sync never deletes a zone.
- **`kubernetes/settings/dns-vars.yaml`,** for `AWS_REGION`, while a cluster lists v0.1's Route 53 entries.
- **v0.1's ownership records**, `a-<name>` and the like, until you delete them ([step 6](#3-take-each-cluster-over)). So do `dns.sops.yaml` and `azure-dns-vars.yaml`: delete them once nothing else uses them.
- **A cluster whose names sat in the parent zone**, where a driver that makes zones serves it, gets its own zone `<cluster>.<dns.infra.zone>`, delegated from the parent. From then on the parent's records under that name are not answered: the routes' names come back once the bridge's external-dns makes them in the new zone, and a record you made by hand there must be made again in the new zone.
- **Sync refuses an OpenTofu plan that deletes a DNS resource**, on every cluster. To delete one on purpose, apply the plan by hand with `autark8s cluster tofu <cluster> -- apply`.
