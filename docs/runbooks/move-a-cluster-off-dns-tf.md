# Moving a cluster off `dns.tf`

- **The goal:** a cluster's DNS is made by `autark8s cluster sync`, with no `dns.tf` in its OpenTofu root and no zone recreated.
- **Triggered by:** stating `dns` in `autark8s.yaml` for a project whose clusters each hold a `dns.tf` that made their DNS, as a v0.1 project's do.

`dns.tf` comes in two shapes: the one an earlier `cluster add --dns` wrote, which makes the API's record in a zone that exists, and an adopter's own, which makes the cluster's zone, its delegation, app zones and their grants. Either way, the first `cluster sync` after the project states `dns` takes the cluster off it: what `dns.tf` made stays at the provider, as it is. From then on sync writes the records and delegations the stated DNS names, and the bridge's external-dns the routes' records; the rest of what `dns.tf` made is nobody's, as [What nobody owns afterwards](#what-nobody-owns-afterwards) says.

No real project has run these steps yet; the live tests at Azure and Route 53 run step 3's commands on a root OpenTofu made.

## 1. State DNS

1. **State the project's DNS** in `autark8s.yaml`: `dns.infra` (zone and provider), `dns.providers` and `dns.zones`, as [DNS](../project/dns.md) says. One Azure provider covers one resource group, so an app zone whose parent is in another resource group gets a provider of its own.
2. **State each cluster's part** in `topology/clusters/<cluster>.yaml`: its `dns.app_zones` and `dns.writers`.

## 2. The drivers and their credentials

1. **Pin each provider's driver** in `mise.toml` and run `mise install`.
2. **(person)** Make the credentials the drivers write with:
   - the admin's, `dns/<provider>.sops.yaml`, and
   - each cluster's writer, `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`:

   ```sh
   autark8s secret new dns/main.sops.yaml tenant_id client_id client_secret
   autark8s secret new --k8s-secret external-dns/dns-main kubernetes/ci/controllers/dns-main.sops.yaml tenant_id client_id client_secret
   ```

   For Azure, `subscription_id` and `resource_group` are the driver's settings, not credentials: state them in `dns.providers.main.settings` in `autark8s.yaml`. Don't reuse `dns.tf`'s `dns.sops.yaml`, which holds `subscription_id`.

3. **Remove v0.1's external-dns and DNS-01 entries** from the cluster's own `kustomization.yaml` files: the writer file is what sync needs, and it refuses the components a cluster with `dns.providers` doesn't take.

## 3. Take each cluster over

1. **Look at the dry run:**

   ```sh
   autark8s cluster sync ci
   ```

   Until the takeover, OpenTofu still reads `dns.tf`'s data sources and configures its provider, so `dns.tf`'s own credentials must still work.

   It shows the takeover, and changes nothing:

   - the records it marks as the cluster's: each that exists unmarked with the values the cluster wants;
   - the ownership records it writes, `_<type>-owner.<name>`, so the bridge's external-dns updates and deletes what v0.1's external-dns made;
   - the cluster's own v0.1 ownership records it deletes, `<type>-<name>`, each whose record is gone and whose name it reads without doubt: one the zone's records could tie to another name form, such as a wildcard word or a prefix of your own, stays and is counted in a note;
   - but never a v0.1 wildcard's, `a-*.<name>`, which sync can't delete: it stays once its record is gone, counted in the same note;
   - each address it removes from the OpenTofu state, with its provider ID;
   - the deletion of `tofu/clusters/ci/dns.tf`;
   - that OpenTofu's plan comes with the sync after the takeover: the takeover run makes none.

   It stops, changing nothing, and names what stopped it:
   - a record that exists unmarked holds other values than the cluster wants (it names both): fix the record;
   - another file of the root (`*.tf`, `*.tofu`, `*.tfvars`) uses what `dns.tf` declares, its provider configuration included, or an override file redeclares it (it names the file and line): remove the use; for a provider configuration, move its `provider` block, with what it reads from `dns.tf`, to another file;
   - the root holds `dns.tofu`, a `*.tf.json`, `*.tofu.json` or `*.tfvars.json`, which sync doesn't read (it names the file): merge `dns.tofu` into `dns.tf`, and write a JSON file as HCL;
   - a `moved` block in `dns.tf` moves to something `dns.tf` doesn't declare as a `resource`: move the block to another file, or remove it;
   - the state still holds a `moved` block's `from`: apply the move first, with `dns.tf` as it is, `autark8s cluster tofu ci -- apply`.

   Then run it again.

   Sync doesn't read modules: a module that relies on a provider configuration only `dns.tf` declares must get one from another file of the root first.

2. **Keep the dry run's output:** each address with its ID is what `tofu import` needs to bring a resource back into the state. `dns.tf` comes back from git.

3. **Apply it:**

   ```sh
   autark8s cluster sync ci --apply
   ```

   It makes the DNS changes, removes the addresses from the state with `tofu state rm`, deletes `dns.tf` and writes the files. It makes no OpenTofu plan and applies none. Nothing `dns.tf` made is changed or deleted at its provider: the zones keep their IDs and name servers. Commit the removal of `dns.tf`.

   A run that stops partway is finished by running it again. It says what stopped it: another holder of the state's lock (the DNS is adopted and the state unchanged), an interrupt during `tofu state rm` (the state may or may not have changed), or a `dns.tf` it couldn't delete (the state no longer holds its resources: delete it, then run sync again).

4. **Run sync again for OpenTofu's plan:**

   ```sh
   autark8s cluster sync ci
   ```

   It plans OpenTofu as any sync does, without `dns.tf`. The plan should hold no DNS change; sync refuses one that deletes a DNS resource. Apply it with `--apply` if it shows other changes.

5. **(person) Hand over by hand what an external-dns with its own `txtPrefix` made,** before the merge that removes it. This applies to a cluster whose v0.1 external-dns set its own `txtPrefix` or `--txt-wildcard-replacement`, such as `extdns-%{record_type}.` with `wildcard`: its ownership TXT is `extdns-a.<name>`, not `a-<name>`, and sync writes ownership records only for the default form. The bridge's names are fixed: no setting changes them.

   - **Find them:** the TXT sets in the cluster's zones whose value starts `heritage=external-dns` and holds `external-dns/owner=<cluster>`, under a name your prefix makes. Sync's dry run notes how many each zone holds, with one example, and changes nothing for them.
   - **For each, write the TXT the bridge's external-dns reads:** `_<type>-owner.<name>`, the type in lower case and `_wildcard` for a leading `*` (`_a-owner.www.ci.infra.example.com`, `_a-owner._wildcard.apps.ci.infra.example.com`). Its value is the old TXT's, with `external-dns/owner=<cluster>-<provider>`, for example `heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana`. The text holds no quote characters, as the bridge's external-dns writes it through every driver; a tool that takes a TXT value in quotes, such as Route 53's, gets them around the text, not in it.
   - **Afterwards** the old TXT can be deleted. Sync never touches it.
   - **Skipped,** the bridge's external-dns never updates or deletes those records; sync goes on noting them, and does nothing else.
   - **Instead,** you can delete the records and their TXT, and let the bridge's external-dns make them again after the merge. The names don't resolve until it does.

6. **Run it again after the merge** that removes v0.1's external-dns: what that external-dns wrote after the takeover gets its ownership record then. The run after that changes nothing.

## What nobody owns afterwards

Neither sync nor the bridge's external-dns changes or deletes these; they stay at the provider until you delete them by hand:

- **A record or zone `dns.tf` made that the stated DNS doesn't name.**
- **A role assignment `dns.tf` made:** dropping a writer from `dns.writers` later doesn't revoke it.
- **A record `dns.tf` made at a zone's apex:** the stated DNS names no record there.

## What stays

- **The zones are not marked as autark8s's:** each run says "exists and autark8s didn't make it" for them. Sync never deletes a zone.
- **v0.1's ownership records**, `a-<name>` and the like, stay while their record does. Once the record is gone, the next sync deletes the cluster's own; one with another value or owner stays, and so does one under a prefix of your own ([step 5](#3-take-each-cluster-over)). So do `dns.sops.yaml` and `azure-dns-vars.yaml`: delete them once nothing else uses them.
- **A cluster whose names sat in the parent zone**, where a driver that makes zones serves it, gets its own zone `<cluster>.<dns.infra.zone>`, delegated from the parent. From then on the parent's records under that name are not answered: the routes' names come back once the bridge's external-dns makes them in the new zone, and a record you made by hand there must be made again in the new zone.
- **Sync refuses an OpenTofu plan that deletes a DNS resource**, on every cluster. To delete one on purpose, apply the plan by hand with `autark8s cluster tofu <cluster> -- apply`.
