# Getting started

How to turn a copy of this repo into your own.

## 1. Get the tools

Install [mise](https://mise.jdx.dev/), then, in your copy:

```
mise install --locked
mise run check
mise run test
```

The scripts need bash 5 or later.

`autark8s-doctor` checks that the machine is ready: the pinned tools, the lock file, a container runtime. `autark8s-doctor admin` also checks what decrypting secrets and running OpenTofu need: your age key, `XDG_RUNTIME_DIR` in memory, and `xorriso`.

`mise run check-bsd` runs the checks and the script tests again on BSD tools, in a container (podman or docker). A Mac's tools are BSD, so it shows what the scripts do there: run it before you change a script.

`scripts/outdated` lists every pinned version that has a newer release, and `scripts/outdated --open-prs` has Renovate open a pull request for each on GitHub. The `renovate` workflow does the same every day once you give it a GitHub App ([its header](../.github/workflows/renovate.yaml) says how); without one it is skipped. `renovate.json` says where the pins are.

Before the first Ansible run on a machine, `mise run ansible-deps` installs the collections the playbooks use. [ansible/README.md](../ansible/README.md) says how a playbook is run.

## 2. Replace the example keys

The repo ships with example keys so that its checks and examples work. They are nothing-up-my-sleeve values: nobody holds their private halves, and anyone can check that.

- **How they are made:** each public key is the SHA-256 hash of a published phrase and a label. No key pair was generated, so there is no private half to leak.
  - An age public key is any 32 bytes, so the recipient is the hash itself.
  - An Ed25519 SSH public key is a point on the curve, which about half of all 32-byte values are. A counter is appended to the label, and the first hash that is a point is the key.
- **How to check:** `scripts/example-keys` holds the phrase and prints the keys: the example admin's age recipient and SSH key, and one age recipient per cluster name. They are the keys in `.sops.yaml` and `ansible/files/admins.pub`.
- **The example secrets:** the encrypted files the repo ships with are encrypted to these keys, with random or placeholder values. They show where each secret lives and what it is called, and nothing can read them.

That makes them safe to leave by accident, and useless to keep: you can't decrypt a secret encrypted to them, and you can't log in with the SSH key. A copy of the repo that still has them is locked out, not exposed. Replace both before you encrypt anything or set up a host.

1. **Your age key,** which decrypts the repo's secrets:

   ```
   mkdir -p ~/.config/sops/age
   age-keygen -o ~/.config/sops/age/keys.txt
   ```

   It prints your public key, which starts with `age1`. Keep the file private and backed up.

2. **`.sops.yaml`:** under `x-admins`, replace `example-admin` and its key with a name for you and your public key. Use that name in every rule under `creation_rules`.

3. **`ansible/files/admins.pub`:** replace the example line with your SSH public key, one line per admin.

4. **The example secrets:** the encrypted files in the repo are encrypted to the example key, so nobody can read them, and Ansible stops at the first one. Delete them:

   ```
   git rm -q ansible/inventory/host_vars/*.sops.yaml ansible/inventory/group_vars/hosts.sops.yaml accounts/hetzner-robot.sops.yaml tofu/clusters/*/dns.sops.yaml kubernetes/infrastructure/controllers/ci/alloy/alloy-ingest.sops.yaml kubernetes/infrastructure/controllers/observability/external-dns-aws.sops.yaml kubernetes/infrastructure/configs/observability/cert-manager-route53.sops.yaml kubernetes/apps/observability/lgtm/*.sops.yaml kubernetes/apps/observability/radar/radar-oidc.sops.yaml kubernetes/apps/ci/arc-runners/arc-github-app.sops.yaml kubernetes/apps/ci/zot/zot-sync-credentials.sops.yaml
   ```

   Section 7 and section 9 say how to make a real one of each: `alloy-ingest` and the hosts' password (section 7), the ingest's password file `ingest-htpasswd`, `observability-s3`, `grafana-oidc`, `radar-oidc`, `alertmanager-slack` and `alertmanager-dead-mans-switch` (section 9), and the CI runners' `arc-github-app` and `zot-sync-credentials` (section 10).

5. **Each host's disk passphrase:** `autark8s-host-luks-init` gives every host in `topology/hosts/` that has none a random `luks_passphrase`, in `ansible/inventory/host_vars/<host>.sops.yaml`. It never replaces one, so run it again whenever you add a host.

6. **Your Hetzner Robot user,** if you rent servers there. `autark8s-robot` reads the webservice user from `accounts/hetzner-robot.sops.yaml`:

   ```
   mkdir -p accounts
   printf 'username: <the webservice user>\npassword: <its password>\n' > accounts/hetzner-robot.sops.yaml
   sops encrypt --in-place accounts/hetzner-robot.sops.yaml
   ```

7. **Each cluster's keys.** The cluster keys under `x-cluster-keys` are examples too: each cluster needs a key of its own, and its own Talos secrets. For every cluster in `topology/clusters/`, with your age key in place and `XDG_RUNTIME_DIR` on tmpfs (on macOS, make a RAM disk with `autark8s-ramdisk`):

   ```
   autark8s-cluster-key-init <cluster>
   autark8s-talos-secrets-init <cluster>
   ```

   The first prints the cluster's age recipient: put it into `.sops.yaml` under `x-cluster-keys`, in place of the example key. The second writes `talos/<cluster>/secrets.sops.yaml` and the public `talos/<cluster>/kubernetes-ca.crt`. Commit the new files. [design/secrets.md](../design/secrets.md) says what each one holds.

8. **Each cluster's OpenTofu state.** State and plans are encrypted before they leave your machine, with a passphrase per cluster:

   ```
   autark8s-tofu-state-init <cluster>
   ```

   It writes `tofu/clusters/<cluster>/state.sops.yaml` and refuses to replace an existing one: **a lost passphrase loses the state**, so commit the file. The state bucket's S3 keys are written by hand, in `tofu/clusters/<cluster>/backend.sops.yaml`, with the key names the wrapper reads:

   ```
   printf 'access_key_id: <the access key>\nsecret_access_key: <its secret>\n' > tofu/clusters/<cluster>/backend.sops.yaml
   sops encrypt --in-place tofu/clusters/<cluster>/backend.sops.yaml
   ```

   Skip `backend.sops.yaml` if your store needs no keys from the wrapper.

## 3. Describe your hosts and clusters

The files under `topology/` are examples: two made-up hosts, one vSwitch, and the clusters `observability` and `ci`. Replace them with your own. [topology/README.md](../topology/README.md) explains every field and every rule, and `mise run check` checks both.

`tofu/modules/topology/tests/real.tftest.hcl` plans each cluster in `topology/` and asserts a few of its values, such as its hosts and its bridge. Rewrite its runs for your clusters in the same change.

Each cluster's Talos machine configs come from its topology file. Two more places shape them, both explained in [talos/README.md](../talos/README.md):

- **`talos/oidc.yaml`:** set `issuer_url` and `client_id` if you want people to sign in to the clusters' API servers through your identity provider. Left empty, the API servers trust no OIDC tokens. If you set them, also set the two groups in `kubernetes/infrastructure/configs/base/oidc-rbac/clusterrolebindings.yaml` to the group values your provider sends in `groups_claim`, each with the `prefix` in front (`oidc:admin` gets cluster-admin, `oidc:developer` gets read-only). Until then they match only groups literally named `admin` and `developer`.
- **`talos/<cluster>/patches/`:** a cluster's own Talos config patches, for every node, a role, a node pool or one node. Rename the example folders `talos/ci/` and `talos/observability/` with your clusters.

## 4. Set up the cluster roots

Each cluster has an OpenTofu root in `tofu/clusters/<cluster>/`, explained in [tofu/clusters/README.md](../tofu/clusters/README.md). The examples are `ci`, `observability` and `example-forgejo`. For each root:

- **The state bucket:** in `versions.tf`, set the S3 backend's `bucket`, `endpoints`, `region` and the state's `key`. The values shipped are placeholders (`example-tofu-state`, `s3.region-1.example.com`). Any S3-compatible store works, such as AWS S3, MinIO or Hetzner Object Storage. The backend sets no `use_lockfile`, because not every store supports the conditional writes the lock needs.
- **The DNS zone:** `dns.tf` creates the cluster's API name in AWS Route 53. Set `dns_zone_id` to the ID of the hosted zone that holds the cluster's `api_hostname` (from `topology/clusters/<cluster>.yaml`), which by [convention](../design/ingress.md#5-names) is `k8s.<cluster>.<zone>`, such as `k8s.ci.infra.example.com`. The zone must already exist. Route 53 is global; the provider's `region` is `us-east-1`, where its API is served.
- **The Route 53 credentials** are the root's own, in `tofu/clusters/<cluster>/dns.sops.yaml`, which `dns.tf` reads. The state bucket's keys are never used for DNS:

  ```
  printf 'access_key_id: <access key ID of an IAM user that may change the zone>\nsecret_access_key: <its secret access key>\n' > tofu/clusters/<cluster>/dns.sops.yaml
  sops encrypt --in-place tofu/clusters/<cluster>/dns.sops.yaml
  ```

  The user needs `route53:ChangeResourceRecordSets`, `route53:ListResourceRecordSets` and `route53:GetHostedZone` on the zone, and `route53:GetChange`.

Then run the root through the wrapper, which decrypts the state passphrase and the bucket's keys for you:

```
autark8s-tofu <cluster> init
autark8s-tofu <cluster> plan
autark8s-tofu <cluster> apply
```

It also needs the cluster's Talos secrets, from which `autark8s-talosconfig` mints the client certificate, and `XDG_RUNTIME_DIR` on tmpfs (step 7 of section 2).

### Using another DNS provider

`dns.tf` is the only DNS code in a root: the `cluster` module outputs the records it needs (`dns_records`), and `dns.tf` creates them. To use another provider, replace `dns.tf` and the provider's entry in `required_providers` in `versions.tf`, then run `tofu init -backend=false` and `tofu providers lock` in the root and commit the new lock file. Nothing in `tofu/modules/` changes. Each entry of `dns_records` is `{name, type, value, ttl}`, with `name` a fully qualified name. Several entries share a name and type when the cluster runs control planes on several hosts: a provider that holds several values in one record set gets one resource per name and type; one that holds one value per record gets one resource per entry. Two examples follow. Neither has been run against a real zone.

**INWX**, from the provider's documentation. The zone must exist at INWX. Credentials are not in the repo: export `INWX_USERNAME`, `INWX_PASSWORD` and, with two-factor login, `INWX_SHARED_SECRET` where you run the wrapper.

```hcl
# This file is the root's DNS: replace it to use another DNS provider.

variable "dns_zone" {
  description = "The zone at INWX that holds the cluster's API name; it must exist."
  type        = string
  default     = "example.com"
}

provider "inwx" {}

# One record per entry: an INWX record holds one value.
resource "inwx_nameserver_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : "${r.name} ${r.type} ${r.value}" => r }

  domain  = var.dns_zone
  name    = each.value.name
  type    = each.value.type
  content = each.value.value
  ttl     = each.value.ttl

  lifecycle {
    precondition {
      condition     = each.value.name == var.dns_zone || endswith(each.value.name, ".${var.dns_zone}")
      error_message = "The record name ${each.value.name} is not in the zone ${var.dns_zone}: set dns_zone to the zone that holds it."
    }
  }
}
```

In `required_providers`:

```hcl
inwx = {
  source  = "inwx/inwx"
  version = "1.7.1"
}
```

**Azure DNS**, with the record in an existing zone and resource group. The `example-forgejo` root is this form, with a service principal's credentials in its `dns.sops.yaml` in place of `az login`. The module's records are `A` records, which is what `azurerm_dns_a_record` creates. Credentials are not in the repo: sign in with `az login`, or export the `ARM_*` variables the provider reads, and set `ARM_SUBSCRIPTION_ID`.

```hcl
# This file is the root's DNS: replace it to use another DNS provider.

variable "dns_zone" {
  description = "The Azure DNS zone that holds the cluster's API name; it must exist."
  type        = string
  default     = "example.com"
}

variable "dns_resource_group" {
  description = "The resource group of that zone."
  type        = string
  default     = "example-dns"
}

provider "azurerm" {
  features {}
}

# One A record per name, with the values of every entry that shares it.
resource "azurerm_dns_a_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : r.name => r... }

  name                = trimsuffix(each.value[0].name, ".${var.dns_zone}")
  zone_name           = var.dns_zone
  resource_group_name = var.dns_resource_group
  ttl                 = each.value[0].ttl
  records             = sort([for r in each.value : r.value])

  lifecycle {
    # trimsuffix would otherwise leave the whole name, and create a record named after it inside the zone.
    precondition {
      condition     = endswith(each.value[0].name, ".${var.dns_zone}")
      error_message = "The record name ${each.value[0].name} is not in the zone ${var.dns_zone}: set dns_zone to the zone that holds it."
    }
  }
}
```

In `required_providers`:

```hcl
azurerm = {
  source  = "hashicorp/azurerm"
  version = "5.15.0"
}
```

## 5. Set up what Flux syncs

Each cluster runs Flux, which applies `kubernetes/` from your repository. [kubernetes/clusters/README.md](../kubernetes/clusters/README.md) explains how the cluster folders are built.

- **The repository Flux syncs from:** in `kubernetes/clusters/settings/repo-vars.yaml`, set `REPO_SYNC_URL` to your own repository's SSH URL: every cluster reads it from there. Flux follows the branch `main`. Set the same repository's HTTPS URL as `REPO_URL`, for what commits to it from a cluster ([image automation](image-automation.md)).
- **Each cluster's generated files:** `kubernetes/clusters/<cluster>/cluster-vars.yaml` and `lb-pools.yaml` come from the cluster's topology file and its vSwitch file. Run `autark8s-render-cluster-vars <cluster>` for each cluster after you change its name, its `id` or its vSwitch addresses, and commit the result. The `cluster-vars` check fails while they are out of date.
- **Each cluster's storage files:** `kubernetes/infrastructure/controllers/<cluster>/topolvm/storage-classes.yaml` and `topolvm-nodes-patch.yaml` come from the cluster's `data_disks` and the host volume groups under them. Run `autark8s-render-storage <cluster>` next to `render-cluster-vars`, after you change a host's storage or a cluster's VMs, and commit the result. The `storage-classes` check fails while they are out of date. A cluster whose VMs have no data disk has no `topolvm/` folder.
- **A cluster's overlays:** for each cluster in `topology/clusters/`, `kubernetes/clusters/<cluster>/` and the three overlays its paths name (`kubernetes/infrastructure/controllers/<cluster>/`, `kubernetes/infrastructure/configs/<cluster>/` and `kubernetes/apps/<cluster>/`) must exist. When you rename an example cluster, rename its folders.

## 6. Bootstrap a cluster

Flux can't install itself, and nothing schedules on a new cluster until it has a network. `autark8s-cluster-bootstrap` does the three things in between, once per cluster. Run it after `autark8s-tofu <cluster> apply` has made the cluster, once what Flux syncs (section 5) is pushed to GitHub. The Git host is GitHub: Flux fetches your repository over SSH with a deploy key, and `autark8s-tools/share/known_hosts.github` holds GitHub's host keys.

1. **Make the deploy key,** with your age key in place and `XDG_RUNTIME_DIR` on tmpfs:

   ```
   autark8s-deploy-key-init <cluster>
   ```

   It stores the private key in `talos/<cluster>/bootstrap.sops.yaml`, which only admins can decrypt (run `autark8s-cluster-key-init <cluster>` first, section 2), and prints the public key. Commit the file.

2. **Add the public key to your GitHub repository** (Settings, Deploy keys) with the title `flux-<cluster>` and _Allow write access_ left off: Flux only reads.

3. **Run the bootstrap:**

   ```
   autark8s-cluster-bootstrap <cluster>
   ```

   It needs `kubectl`, `helm`, `flux`, `kustomize`, `yq` and `sops` from `mise install`, and reaches the API through `autark8s-kubeconfig`. It does, in order:

   1. **`cni`:** installs Cilium with the chart version and values Flux will use, waits for the Cilium agents, then for every node of the cluster's topology to register and be Ready.
   2. **`security`:** applies the cluster-wide Cilium policies from `kubernetes/infrastructure/configs/base/security`, which give pods DNS and the API server under default deny.
   3. **`flux`:** installs the Flux Operator, creates the secrets `flux-system` (the deploy key) and `sops-age` (the cluster's age key), and applies the FluxInstance.

   Each step waits for what it needs and prints one line. A re-run changes nothing, and `--only cni|security|flux` runs one step. [design/bootstrap.md](../design/bootstrap.md#3-the-order-and-why) explains why they come in this order.

4. **Watch Flux take over.** The FluxInstance syncs `kubernetes/clusters/<cluster>` from `REPO_SYNC_URL` in `kubernetes/clusters/settings/repo-vars.yaml`, and the layers `infra-controllers`, `infra-configs` and `apps` follow. Flux adopts Cilium, the policies and itself:

   ```
   eval "$(autark8s-kubeconfig <cluster>)"
   kubectl -n flux-system get kustomizations
   ```

   `infra-controllers` becomes Ready first, then `infra-configs`. If a layer stays unready, `kubectl -n flux-system describe kustomization <name>` says why. A fetch error usually means the deploy key isn't on the repository, or the URL is wrong.

## 7. Say where the hosts and clusters send their telemetry

Every host and every cluster except `observability` runs Alloy, which sends its metrics and logs to the observability cluster's ingest. `observability` writes to its own backends. The ingest's name is `observability.<DNS_DOMAIN>`, with `DNS_DOMAIN` from section 8: `observability.infra.example.com` with the placeholders. The clusters take it from `DNS_DOMAIN`; the hosts have it in their own file.

**The hosts.** Ansible reads the address and the password from `ansible/inventory/group_vars/hosts.sops.yaml`:

```
mkdir -p ansible/inventory/group_vars
cat > ansible/inventory/group_vars/hosts.sops.yaml <<'VARS'
alloy_ingest_url_unencrypted: https://observability.infra.example.com
alloy_ingest_password: <the password>
VARS
sops encrypt --in-place ansible/inventory/group_vars/hosts.sops.yaml
```

- **`alloy_ingest_url_unencrypted`** is the name your observability cluster's ingest answers on: pick it under a domain you control. SOPS leaves a key that ends in `_unencrypted` readable, so the address shows in a diff.
- **`alloy_ingest_password`** is the one password all hosts share, which the ingest expects for the user `hosts`.
- Change the file later with `sops edit`, never in an editor: the file's integrity check covers the readable value too, and a hand edit makes the file unreadable.

**The clusters.**

- **The address:** nothing to set. The file `kubernetes/infrastructure/controllers/base/alloy/write/remote/egress-to-ingest.yaml` says `observability.${DNS_DOMAIN}`, which Flux fills in from `dns-vars`: its network policy allows Alloy to reach it, and the component's `kustomization.yaml` copies it into the environment of both Alloy releases, which build every ingest URL from it. Your ingest must answer on that name; section 8's `DNS_DOMAIN` is the one place.
- **The credential:** each writer cluster's Alloy signs in to the ingest with the Secret `alloy-ingest` in `kubernetes/infrastructure/controllers/<cluster>/alloy/alloy-ingest.sops.yaml`, with the keys `username` and `password`. The example is encrypted to the example keys, so nobody can read it: you deleted it in section 2. Write your own for each cluster that has the folder (`ci` here), with the cluster's name as the username, which the ingest takes as the cluster's tenant, and a random password. The ingest has to know the same pair. The cluster's key must already be in `.sops.yaml` (section 2), because the file is encrypted to the admins and that cluster's key:

  ```
  openssl rand -hex 32 | { read -r pw; printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: alloy-ingest\n  namespace: alloy\nstringData:\n  username: <cluster>\n  password: %s\n' "$pw"; } |
    sops encrypt --filename-override kubernetes/infrastructure/controllers/<cluster>/alloy/alloy-ingest.sops.yaml /dev/stdin > kubernetes/infrastructure/controllers/<cluster>/alloy/alloy-ingest.sops.yaml
  ```

  Keep the password where you can read it again for the ingest: decrypt it with `sops decrypt`. The ingest holds a hash of each cluster's password and of the hosts' (section 9).

## 8. Set up the cluster's DNS and certificates

The cluster that runs the Gateway (`observability` here) serves HTTPS through one Gateway. external-dns writes the records of its HTTPRoutes into a DNS zone, and cert-manager's ClusterIssuer `letsencrypt-dns01` gets Let's Encrypt certificates for the apps' listeners through DNS-01, which writes a TXT record in the same zone. A cluster picks its DNS provider by listing that provider's Component: `../base/external-dns/provider/<provider>` in its controllers layer, exactly one, and `../base/letsencrypt-dns01/provider/<provider>` in its configs layer. The two providers shipped are `route53` and `azure-dns`; the example clusters list `route53`, and the `dns-provider` check fails a cluster that lists a base with no provider. The rest of this section is the Route 53 walk-through; the Azure DNS part is at its end. An app brings its own `ListenerSet` and certificate in its namespace, which carries the label `autark8s.org/gateway-attach: "true"`.

**The settings** are in one file, `kubernetes/clusters/settings/dns-vars.yaml`, and Flux substitutes them wherever a manifest of the infrastructure layers says `${NAME}`:

| Key          | Set it to                                                                                                                                                                                | Used by                                                                                |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `DNS_DOMAIN` | The name of your hosted zone (`infra.example.com`). The platform's own names are under `<cluster>.<DNS_DOMAIN>`; an app's name is free ([the convention](../design/ingress.md#5-names)). | external-dns's domain filter, the clusters' ingest name (`observability.<DNS_DOMAIN>`) |
| `AWS_REGION` | `us-east-1`: Route 53 is global, and its API is served from there                                                                                                                        | external-dns, the issuer's solver                                                      |
| `ACME_EMAIL` | An address you read: Let's Encrypt writes to it about the account and expiring certificates                                                                                              | The ClusterIssuer `letsencrypt-dns01`                                                  |

external-dns touches only the records under `<cluster>.<DNS_DOMAIN>` and marks each with a TXT record that holds the cluster's name. The clusters' ingest name of section 7 follows `DNS_DOMAIN` too: it is `observability.<DNS_DOMAIN>`, so `observability.infra.example.com` with the placeholders, and a name your app's listener must serve. Only the hosts' `alloy_ingest_url_unencrypted` is set separately.

The issuer uses Let's Encrypt's production host only.

**The secrets.** Bare metal has no IAM role for a pod to assume, so each controller signs in with the keys of an IAM user. The files shipped here are encrypted to the example keys with AWS's documented example keys, so nobody can read them, and you deleted them in section 2. Write your own, one IAM user for each:

Neither controller is told which zone to use: each finds the zone whose name matches a record's name closest. So one zone for every cluster works, and so does a zone per cluster named `<cluster>.<DNS_DOMAIN>`; the IAM policies below decide which zones a cluster can change.

- **external-dns:** the Secret `external-dns-aws` in `kubernetes/infrastructure/controllers/observability/external-dns-aws.sops.yaml`. The user's policy (replace `<zone id>` with the zone's ID, once per zone the cluster writes):

  ```json
  {
    "Version": "2012-10-17",
    "Statement": [
      {
        "Effect": "Allow",
        "Action": [
          "route53:ChangeResourceRecordSets",
          "route53:ListResourceRecordSets",
          "route53:ListTagsForResources"
        ],
        "Resource": "arn:aws:route53:::hostedzone/<zone id>"
      },
      { "Effect": "Allow", "Action": "route53:ListHostedZones", "Resource": "*" }
    ]
  }
  ```

- **cert-manager:** the Secret `cert-manager-route53` in `kubernetes/infrastructure/configs/observability/cert-manager-route53.sops.yaml`. The user's policy:

  ```json
  {
    "Version": "2012-10-17",
    "Statement": [
      { "Effect": "Allow", "Action": "route53:GetChange", "Resource": "arn:aws:route53:::change/*" },
      {
        "Effect": "Allow",
        "Action": ["route53:ChangeResourceRecordSets", "route53:ListResourceRecordSets"],
        "Resource": "arn:aws:route53:::hostedzone/<zone id>"
      },
      { "Effect": "Allow", "Action": "route53:ListHostedZonesByName", "Resource": "*" }
    ]
  }
  ```

Create an access key for each user, then encrypt the Secret to the admins and the cluster's key (section 2), with the keys `access_key_id` and `secret_access_key`. The key never touches a file in plain text:

```
read -r id; read -rs secret   # paste the two values
printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: external-dns-aws\n  namespace: external-dns\nstringData:\n  access_key_id: %s\n  secret_access_key: %s\n' "$id" "$secret" |
  sops encrypt --filename-override kubernetes/infrastructure/controllers/observability/external-dns-aws.sops.yaml /dev/stdin > kubernetes/infrastructure/controllers/observability/external-dns-aws.sops.yaml
```

For cert-manager, the same with `name: cert-manager-route53`, `namespace: cert-manager` and the path `kubernetes/infrastructure/configs/observability/cert-manager-route53.sops.yaml`.

**Azure DNS,** as the `example-forgejo` cluster uses it. In the cluster's two layers, list `../base/external-dns/provider/azure-dns` and `../base/letsencrypt-dns01/provider/azure-dns` in place of the `route53` Components, and use the Secrets below in place of the two AWS ones. `AWS_REGION` is then unused.

- **Settings:** `kubernetes/clusters/settings/azure-dns-vars.yaml` holds `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID`, `AZURE_DNS_RESOURCE_GROUP` (the resource group that holds the zones) and `AZURE_DNS_CLIENT_ID` (the service principal's application ID). They read only the issuer's solver. A project on Route 53 only may delete the file and its line in `settings/kustomization.yaml`.
- **external-dns:** the Secret `external-dns-azure` in the namespace `external-dns`, with one key, `azure.json`. Its content is the JSON that external-dns documents for the Azure provider: `tenantId`, `subscriptionId`, `resourceGroup`, `aadClientId` and `aadClientSecret`. The Component mounts it at `/etc/kubernetes`.
- **cert-manager:** the Secret `cert-manager-azure-dns` in the namespace `cert-manager`, with one key, `client_secret`: the service principal's secret.
- **The zone:** neither tool is given a zone name. external-dns lists the zones of the resource group and filters them by the domain filter. The issuer's solver omits `hostedZoneName`, so cert-manager looks up the zone of each name and checks that it is in the resource group. One shared zone and a zone per cluster both work, as long as the zones are in that resource group.
- **Not checked against Azure:** the Components build and render, and the chart accepts their values, but nothing here ran against Azure DNS. The roles the service principals need are not stated here: read the permissions in the [external-dns Azure tutorial](https://github.com/kubernetes-sigs/external-dns/blob/v0.24.0/docs/tutorials/azure.md) and [cert-manager's Azure DNS page](https://cert-manager.io/docs/configuration/acme/dns01/azuredns/).

**Another DNS provider.** Add a Component beside the two shipped ones in each base (`provider/<name>`): in external-dns's, a patch of the HelmRelease with its `provider` and credentials; in the issuer's, a JSON patch that adds the `dns01` solver of your provider to `/spec/acme/solvers`. Then list them in the cluster and write the Secrets they read. external-dns supports many providers and cert-manager has solvers for several; each project's documentation has the settings.

## 9. Set up the observability stack

The observability cluster runs Mimir, Loki, Tempo and Grafana in the namespace `lgtm`, and Radar in `radar`. Grafana and Radar answer on `grafana.<cluster>.<DNS_DOMAIN>` and `radar.<cluster>.<DNS_DOMAIN>`. The stack's folder in the cluster, `kubernetes/apps/observability/lgtm/`, and `operator-oidc-vars.yaml` in `kubernetes/clusters/settings/` hold what is yours.

**The object store.** `kubernetes/apps/observability/lgtm/object-storage.yaml` names any S3-compatible store: its endpoint (`S3_ENDPOINT`, a host name without the scheme, with the buckets at `<bucket>.<endpoint>`), its region and one bucket each for Mimir, Loki and Tempo. Create the three buckets, set the values, and write the credential as the Secret `observability-s3`. The network policy beside it, `object-storage-egress.yaml`, lets Mimir, Loki and Tempo reach the store: write the same endpoint there. The store is this stack's own: another app, or another cluster, can use a different one the same way:

```
read -r id; read -rs secret   # paste the two values
printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: observability-s3\n  namespace: lgtm\nstringData:\n  AWS_ACCESS_KEY_ID: %s\n  AWS_SECRET_ACCESS_KEY: %s\n' "$id" "$secret" |
  sops encrypt --filename-override kubernetes/apps/observability/lgtm/observability-s3.sops.yaml /dev/stdin > kubernetes/apps/observability/lgtm/observability-s3.sops.yaml
```

**The sign-in.** Grafana and Radar sign people in through the OpenID Connect provider of `talos/oidc.yaml`, and cannot be switched off: until `operator-oidc-vars.yaml` holds your provider's values, nobody signs in (Radar does not start without a reachable issuer).

1. In your provider, register two clients, `grafana` and `radar`, with the redirect URIs `https://grafana.<cluster>.<DNS_DOMAIN>/login/generic_oauth` and `https://radar.<cluster>.<DNS_DOMAIN>/auth/callback`, and make every token carry the groups in the claim `roles`.
2. In `kubernetes/clusters/settings/operator-oidc-vars.yaml`, set the issuer and its host, and the provider's three endpoints (Grafana does not read them from the issuer). The issuer, the claims and the prefix must equal `talos/oidc.yaml`; the `operator-oidc-vars` check holds them equal. Write each client's ID where the app reads it: Grafana's in `kubernetes/apps/base/lgtm/grafana/settings.yaml`, Radar's in `kubernetes/apps/base/radar/oidc-values.yaml`.
3. Write each client's secret, for `grafana-oidc` in `lgtm` and `radar-oidc` in `radar`, with the key `client-secret` and the path `kubernetes/apps/observability/lgtm/grafana-oidc.sops.yaml` or `kubernetes/apps/observability/radar/radar-oidc.sops.yaml`, the same way as `observability-s3` above.
4. The group `admin` is Admin in Grafana, and `developer` is Viewer; no one else signs in. In the clusters the same groups are bound by the `oidc:` bindings of `kubernetes/infrastructure/configs/base/oidc-rbac`, and Radar acts as the person.

Grafana has no password login and no built-in admin. To turn them on, for example before the provider works, list `grafana-local-admin.yaml` under `patches` in `kubernetes/apps/observability/lgtm/kustomization.yaml`, with the target `kind: ConfigMap` and `name: grafana-settings`. The admin's password is then in the Secret `grafana` of `lgtm`.

**Alert delivery.** Each tenant (`ci`, `observability`, `hosts`) posts to its own Slack incoming webhook, and the Watchdog alert pings a dead man's switch URL, a service that notifies you when the pings stop. Write the Secrets `alertmanager-slack` (one key per tenant) and `alertmanager-dead-mans-switch` (the key `url`) in `lgtm`, the same way as above, and write the host of that URL into `alertmanager-egress.yaml` beside them, which lets Alertmanager reach it.

**The ingest.** The ingest accepts the users `ci` and `hosts`, each with the password that cluster's Alloy or the hosts send (section 7). Write the Secret `ingest-htpasswd`, whose key `.htpasswd` holds one `<user>:{SHA}…` line per user: Envoy Gateway reads no other hash. Hash each password without printing it, then encrypt the Secret as above:

```
read -rs ci_pw; read -rs hosts_pw   # paste the two passwords
{ printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: ingest-htpasswd\n  namespace: lgtm\nstringData:\n  .htpasswd: |\n';
  printf '%s' "$ci_pw" | htpasswd -i -s -n ci | sed 's/^/    /'; printf '%s' "$hosts_pw" | htpasswd -i -s -n hosts | sed 's/^/    /'; } |
  sops encrypt --filename-override kubernetes/apps/observability/lgtm/ingest-htpasswd.sops.yaml /dev/stdin > kubernetes/apps/observability/lgtm/ingest-htpasswd.sops.yaml
```

**The dashboards.** `dashboards/` holds the dashboards; [connect-grafana-to-the-dashboards.md](runbooks/connect-grafana-to-the-dashboards.md) connects Grafana to your repository with a GitHub App.

## 10. Set up the CI runners

The `ci` cluster runs GitHub Actions runners with Actions Runner Controller (ARC) in `arc-runners`, a pull-through registry cache (Zot, in `zot`, for Docker Hub and ghcr.io) and a shared BuildKit cache (`buildkit`). Two scale sets take jobs: `runs-on: autark8s-ci-lite` and `runs-on: autark8s-ci-heavy`. They are sized for the example nodes `ci-services` (16 GiB, a 200 GiB data disk) and `ci-runners` (48 GiB, 16 vCPUs, a 300 GiB data disk); change the sizes in `kubernetes/apps/ci/` when your nodes differ.

**The organisation.** Set `githubConfigUrl` in `kubernetes/apps/ci/arc-runners/scale-set-patch.yaml` to your organisation (`https://github.com/<org>`), or to one repository (`https://github.com/<org>/<repo>`). The patch applies to both scale sets.

**The GitHub App.** ARC registers runners as a GitHub App. Following ARC's documentation ("Authenticating to the GitHub API", not checked against the version pinned here, so confirm the permissions there):

1. In the organisation's settings, Developer settings, GitHub Apps, create an App with these permissions. Repository: Actions read-only, Administration read and write, Metadata read-only. Organization: Self-hosted runners read and write. No webhook is needed.
2. Generate a private key (a `.pem` file) and install the App on the organisation, for all the repositories that use the runners. The App ID is on the App's page; the installation ID is the number at the end of the installation's URL.
3. Write the Secret `arc-github-app` in `arc-runners`, with the private key read from the file:

```
read -r app_id; read -r installation_id   # paste the two IDs
{ printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: arc-github-app\n  namespace: arc-runners\nstringData:\n  github_app_id: "%s"\n  github_app_installation_id: "%s"\n  github_app_private_key: |\n' "$app_id" "$installation_id"
  sed 's/^/    /' <path to the .pem file>; } |
  sops encrypt --filename-override kubernetes/apps/ci/arc-runners/arc-github-app.sops.yaml /dev/stdin > kubernetes/apps/ci/arc-runners/arc-github-app.sops.yaml
```

**The Docker Hub credential.** Zot signs in to Docker Hub with an access token, so anonymous pull limits do not stop the runners. Create a read-only access token in Docker Hub and write the Secret `zot-sync-credentials` in `zot`, whose key `credentials.json` holds `{"index.docker.io": {"username": "<user>", "password": "<token>"}}`, the same way as above, with the path `kubernetes/apps/ci/zot/zot-sync-credentials.sops.yaml`. ghcr.io needs no credential.

A workflow then names a size in `runs-on`. [ci-jobs-slow-or-queued.md](troubleshooting/ci-jobs-slow-or-queued.md) says what to check when jobs wait.

## 11. Find a host

If you rent servers at Hetzner, [`autark8s-hetzner-auction-watch`](hetzner-auction-watch.md) alerts when the Server Auction lists one that is good value by your own measure.

## 12. Operating it

Once the first cluster runs, the rest of the work is in three folders: [runbooks](runbooks/README.md) for a goal such as a new person's machine or one more cluster, [procedures](procedures/README.md) for the steps they share, and [troubleshooting](troubleshooting/README.md) for when something isn't as it should be. [runbook-writing-guide.md](runbook-writing-guide.md) says how they are written.
