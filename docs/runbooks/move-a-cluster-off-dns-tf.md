# Moving a cluster off `dns.tf`

- **The goal:** a cluster's DNS is made by `autark8s cluster sync`, with no `dns.tf` in its OpenTofu root, no provider only it used, and no zone recreated.
- **Triggered by:** stating `dns.infra.provider` in `autark8s.yaml`, with `dns.providers`, for a project whose clusters each hold a `dns.tf` that made their DNS, as a v0.1 project's do. Without `dns.infra.provider` sync takes nothing over, whatever app zones the project states: it keeps `dns.tf` and its state, and says so in one line.

If a result is not what a step says, stop and ask for help.

`dns.tf` comes in two shapes: the one an earlier `cluster add --dns` wrote, which makes the API's record in a zone that exists, and an adopter's own, which makes the cluster's zone, its delegation, app zones and their grants. Either way, the first `cluster sync` after the project states `dns.infra.provider` takes the cluster off it: what `dns.tf` made stays at the provider, as it is. From then on sync writes the records and delegations the stated DNS names, and the bridge's external-dns the routes' records; the rest of what `dns.tf` made is nobody's, as [What nobody owns afterwards](#what-nobody-owns-afterwards) says.

First run on a real project on `v0.2.0-rc.2` with `autark8s-dns-azure` 0.2.0 (one cluster, an adopter's own `dns.tf`, one app zone without `parent`, v0.1's external-dns with its own `txtPrefix`); the live tests at Azure and Route 53 run step 3's commands on a root OpenTofu made.

## 1. State DNS

1. **State the project's DNS** in `autark8s.yaml`: `dns.infra` (zone and provider), `dns.providers` and `dns.zones`, as [DNS](../project/dns.md) says. One Azure provider covers one resource group, so an app zone whose parent is in another resource group gets a provider of its own.
2. **State each cluster's part** in `topology/clusters/<cluster>.yaml`: its `dns.app_zones`, `dns.writers`, and `certificates.issuers` (for example `[letsencrypt-dns01]`, or `[selfsigned]` for an internal cluster).
3. **Pin each provider's driver** in `mise.toml` and run `mise install`.
4. **Move `DNS_DOMAIN` and `ACME_EMAIL` into `autark8s.yaml`,** in one change:
   - Add `dns.infra.zone` with the value of `DNS_DOMAIN`.
   - If a cluster has a Let's Encrypt issuer, add `certificates.issuers.letsencrypt-dns01` with the value of `ACME_EMAIL`:

     ```yaml
     certificates:
       issuers:
         letsencrypt-dns01:
           acme:
             server: https://acme-v02.api.letsencrypt.org/directory
             email: <ACME_EMAIL>
             challenge: dns01
     ```

   - Remove `DNS_DOMAIN` and `ACME_EMAIL` from `kubernetes/settings/dns-vars.yaml`. Keep `AWS_REGION` while a cluster lists v0.1's Route 53 entries. If nothing is left, delete the file and its line in `kubernetes/settings/kustomization.yaml`.
   - Run sync for every cluster:

     ```sh
     autark8s cluster sync <cluster> --files-only
     ```

   - Commit all of these changes together. The dry run in [section 3](#3-take-each-cluster-over) stops while `dns-vars.yaml` sets either variable.

## 2. The drivers' credentials

1. Make the credentials the drivers write with: the admin's, `dns/<provider>.sops.yaml`, and each cluster's writer, `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`. A cluster that runs v0.1's external-dns gets its writer only in step 5 of [section 3](#3-take-each-cluster-over): until then, sync refuses one.

   ```sh
   autark8s secret new dns/main.sops.yaml tenant_id client_id client_secret
   # Not for a cluster that runs v0.1's external-dns:
   autark8s secret new --k8s-secret external-dns/dns-main kubernetes/ci/controllers/dns-main.sops.yaml tenant_id client_id client_secret
   ```

   For Azure, `subscription_id` and `resource_group` are the driver's settings, not credentials: state them in `dns.providers.main.settings` in `autark8s.yaml`. Don't reuse `dns.tf`'s `dns.sops.yaml`, which holds `subscription_id`.

2. **A cluster that runs v0.1's external-dns and DNS-01 issuer keeps their entries** in its own `kustomization.yaml` files until step 5 of [section 3](#3-take-each-cluster-over). `autark8s cluster component add` no longer adds them; the manifests stay through v0.2 and go in v0.3.0.

## 3. Take each cluster over

1. **Look at the dry run:**

   ```sh
   autark8s cluster sync ci
   ```

   Until the takeover, OpenTofu still reads `dns.tf`'s data sources and configures its provider, so `dns.tf`'s own credentials must still work.

   It shows the takeover, and changes nothing:

   - the records it marks as the cluster's: each that exists unmarked with the values the cluster wants;
   - in each zone that holds TXT sets naming the cluster's v0.1 external-dns as their owner, a note of how many, with one example: step 5 of [section 3](#3-take-each-cluster-over) hands them over;
   - each address it removes from the OpenTofu state, a resource with its provider ID; a data source of `dns.tf` has none to keep;
   - the `aws` and `azurerm` providers it takes out of `tofu/clusters/ci/versions.tf` and `.terraform.lock.hcl`, because nothing else uses them;
   - the deletion of `tofu/clusters/ci/dns.tf`;
   - that OpenTofu's plan comes with the sync after the takeover: the takeover run makes none.

   It stops before taking anything over and prints the refusal. Two cases worth knowing before you start:

   - **References and overrides in other root files** (`*.tf`, `*.tofu`, `*.tfvars`; hidden files are skipped except `.*.auto.tfvars` and `.*.auto.tfvars.json`): remove the use; for a `provider` block, move it with what it reads from `dns.tf` to another file.
   - **Modules with only data sources, or never applied:** sync doesn't read modules, so it only detects a module's reliance on a `dns.tf` provider block through resources in the state. Give such a module its provider's configuration in another file of the root first.

   Two refusals need an OpenTofu command before you run sync again:

   - **Unapplied `moved` block:** run `autark8s cluster tofu ci -- apply` first with `dns.tf` as it is.
   - **Stranded resource you no longer want OpenTofu to manage:** run `autark8s cluster tofu ci -- state rm <address>`; it stays at the provider as it is (to keep managing it, move its block and provider configuration to another file instead).

   Fix what stopped it, then run `autark8s cluster sync ci` again.

   [What stays](#what-stays) says which other providers sync leaves, without a word in the dry run.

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

5. **Hand the cluster's external-dns records to the bridge's external-dns,** for each cluster whose v0.1 external-dns made records. Sync writes and deletes no external-dns ownership record; until this is done, the bridge's external-dns never updates or deletes those records.
   - **In the merge that removes v0.1's external-dns:**
     1. Make the cluster's writer file for each provider as in [section 2](#2-the-drivers-credentials), and fill it from v0.1's external-dns credentials. This one writer answers the DNS-01 challenges too, and is the one `dns.writers` names.

        | v0.1's file in `kubernetes/<cluster>/controllers/` | Its values                                   | The writer file's                         |
        | -------------------------------------------------- | -------------------------------------------- | ----------------------------------------- |
        | `external-dns-azure.sops.yaml`, in `azure.json`    | `tenantId`, `aadClientId`, `aadClientSecret` | `tenant_id`, `client_id`, `client_secret` |
        | `external-dns-aws.sops.yaml`                       | `access_key_id`, `secret_access_key`         | the same names                            |

     2. Remove v0.1's external-dns and DNS-01 issuer entries from the cluster's own `kustomization.yaml` files, and delete the credentials files those entries name.
     3. Run `autark8s cluster sync <cluster>`. Each `dns: would grant` line is a grant the writer still lacks; with a provider in `dns.writers` and no such line, sync found its grants there.
     4. Run `autark8s cluster sync <cluster> --apply`, or with `--files-only` if step 3 printed no `dns: would` line.
     5. Commit the generated files and `adi-bridge-tsig.sops.yaml` with the rest: Flux must not prune v0.1's external-dns before its replacement exists.
     6. Run `mise run check`. Its `kustomize` check builds the rendered bridge with the platform's files, which `kustomize build` by hand can't; its `cluster-files` check fails while a generated file is missing.

   - **Find them:** the TXT sets in the cluster's zones whose value starts `heritage=external-dns` and holds `external-dns/owner=<cluster>`; Azure keeps the value's quotes. v0.1's external-dns named them `<type>-<name>`, as `a-grafana.ci.infra.example.com` and `a-*.apps.ci.infra.example.com`, unless it set its own `txtPrefix` or `--txt-wildcard-replacement`. Sync's dry run notes how many each zone holds, with one example. List each zone's into `old.txt`, a name and a value on each line:

     ```sh
     az network dns record-set txt list -g <resource_group> -z <zone> --query '[].[fqdn, TXTRecords[0].value[0]]' -o tsv >old.txt
     # or, at Route 53:
     aws route53 list-resource-record-sets --hosted-zone-id <id> --query "ResourceRecordSets[?Type=='TXT'].[Name, ResourceRecords[0].Value]" --output text >old.txt
     ```

   - **Either, just before the merge that removes v0.1's external-dns, write for each the TXT the bridge's external-dns reads:** `_<type>-owner.<name>`, the type in lower case and `_wildcard` for a leading `*`. Its value is the old TXT's, with `external-dns/owner=<cluster>-<provider>`. The text holds no quote characters, as the bridge's external-dns writes it through every driver; a tool that takes a TXT value in quotes, such as Route 53's, gets them around the text, not in it.
     This writes them to `new.txt` from a zone's `old.txt`, for cluster `ci` and the zone's provider, here `main`. For a `txtPrefix` such as `extdns-%{record_type}.`, put `^extdns-(a|aaaa|cname)\.` in place of `^(a|aaaa|cname)-`; for another `--txt-wildcard-replacement` word than `wildcard`, put it in its place.

     ```sh
     sed -nE '/external-dns\/owner=ci(,|"|$)/{
       s/"//g
       s/\.?[[:space:]]+/ /
       s/^(a|aaaa|cname)-/_\1-owner./
       s/^([^ ]*-owner\.)(\*|\\052|wildcard)([. ])/\1_wildcard\3/
       s/(external-dns\/owner=ci)(,|$)/\1-main\2/
       p
     }' old.txt >new.txt
     ```

     `new.txt` should hold one line for each set sync's note counts, each starting `_a-owner.`, `_aaaa-owner.` or `_cname-owner.`. Write each at the provider, then check them all:

     ```sh
     while read -r name value; do
       rest="${name#_}"; type="${rest%%-owner.*}"; record="${rest#*-owner.}"
       if [ "$(dig +short TXT "$name" | tr -d '"')" = "$value" ] && [ -n "$(dig +short "$type" "${record/#_wildcard/*}")" ]; then
         echo "ok $name"
       else
         echo "WRONG $name"
       fi
     done <new.txt
     ```

     Expected: `ok` on every line. A name written a moment ago can take a few minutes. `WRONG` means the TXT differs from its line, or no record of its type is at the name.

   - **Or, once the merge has removed v0.1's external-dns, delete the records and their TXT,** and let the bridge's external-dns make them again. Done before, v0.1's external-dns makes both again, still owned by `<cluster>`. The names don't resolve until the bridge's external-dns makes them.

6. **Delete the old TXT after the merge** that removes v0.1's external-dns, where step 5 wrote the `_<type>-owner.` TXT: each `external-dns/owner=<cluster>` TXT whose record has its `_<type>-owner.` TXT, or whose record is gone. A record v0.1's external-dns made after step 5 gets its `_<type>-owner.` TXT first. Once they are gone, sync's note goes away.

   Neither that nor external-dns's `All records are already up to date` shows that the bridge's external-dns owns the records: it logs the same for records it leaves alone. Look at the provider when a handed-over record's route first changes or goes: the record should follow it.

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
- **v0.1's ownership records**, `a-<name>` and the like, until you delete them (step 6 of [section 3](#3-take-each-cluster-over)). So do `dns.sops.yaml` and `azure-dns-vars.yaml`: delete them once nothing else uses them.
- **A cluster whose names sat in the parent zone**, where a driver that makes zones serves it, gets its own zone `<cluster>.<dns.infra.zone>`, delegated from the parent. From then on the parent's records under that name are not answered: the routes' names come back once the bridge's external-dns makes them in the new zone, and a record you made by hand there must be made again in the new zone.
- **Sync refuses an OpenTofu plan that deletes a DNS resource**, on every cluster. To delete one on purpose, apply the plan by hand with `autark8s cluster tofu <cluster> -- apply`.
