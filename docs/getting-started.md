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

`scripts/doctor` checks that the machine is ready: the pinned tools, the lock file, a container runtime. `scripts/doctor admin` also checks what decrypting secrets and running OpenTofu need: your age key, `XDG_RUNTIME_DIR` in memory, and `xorriso`.

`mise run check-bsd` runs the checks and the script tests again on BSD tools, in a container (podman or docker). A Mac's tools are BSD, so it shows what the scripts do there: run it before you change a script.

`scripts/outdated` lists every pinned version that has a newer release, and `scripts/outdated --open-prs` has Renovate open a pull request for each on GitHub. `renovate.json` says where the pins are.

Before the first Ansible run on a machine, `mise run ansible-deps` installs the collections the playbooks use. [ansible/README.md](../ansible/README.md) says how a playbook is run.

## 2. Replace the example keys

The repo ships with example keys so that its checks and examples work. They are nothing-up-my-sleeve values: each public key is the hash of a published phrase, so no private key was ever made for it and nobody can use it. `scripts/example-keys` prints them, and [design/secrets.md](../design/secrets.md) explains how they are derived.

That makes them safe to leave by accident, and useless to keep: you can't decrypt a secret encrypted to them, and you can't log in with the SSH key. Replace both before you encrypt anything or set up a server.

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
   git rm -q ansible/inventory/host_vars/*.sops.yaml ansible/inventory/group_vars/hosts.sops.yaml accounts/hetzner-robot.sops.yaml
   ```

5. **Each server's disk passphrase:** `scripts/host-luks-init` gives every server in `topology/hosts/` that has none a random `luks_passphrase`, in `ansible/inventory/host_vars/<server>.sops.yaml`. It never replaces one, so run it again whenever you add a server.

6. **Your Hetzner Robot user,** if you rent servers there. `scripts/robot` reads the webservice user from `accounts/hetzner-robot.sops.yaml`:

   ```
   mkdir -p accounts
   printf 'username: <the webservice user>\npassword: <its password>\n' > accounts/hetzner-robot.sops.yaml
   sops encrypt --in-place accounts/hetzner-robot.sops.yaml
   ```

7. **Each cluster's keys.** The cluster keys under `x-cluster-keys` are examples too: each cluster needs a key of its own, and its own Talos secrets. For every cluster in `topology/clusters/`, with your age key in place and `XDG_RUNTIME_DIR` on tmpfs (on macOS, make a RAM disk with `scripts/ramdisk`):

   ```
   scripts/cluster-key-init <cluster>
   scripts/talos-secrets-init <cluster>
   ```

   The first prints the cluster's age recipient: put it into `.sops.yaml` under `x-cluster-keys`, in place of the example key. The second writes `talos/<cluster>/secrets.sops.yaml` and the public `talos/<cluster>/kubernetes-ca.crt`. Commit the new files. [design/secrets.md](../design/secrets.md) says what each one holds.

8. **Each cluster's OpenTofu state.** State and plans are encrypted before they leave your machine, with a passphrase per cluster:

   ```
   scripts/tofu-state-init <cluster>
   ```

   It writes `tofu/clusters/<cluster>/state.sops.yaml` and refuses to replace an existing one: **a lost passphrase loses the state**, so commit the file. The state bucket's S3 keys are written by hand, in `tofu/clusters/<cluster>/backend.sops.yaml`, with the key names the wrapper reads:

   ```
   printf 'access_key_id: <the access key>\nsecret_access_key: <its secret>\n' > tofu/clusters/<cluster>/backend.sops.yaml
   sops encrypt --in-place tofu/clusters/<cluster>/backend.sops.yaml
   ```

   Skip `backend.sops.yaml` if your store needs no keys from the wrapper.

## 3. Describe your servers and clusters

The files under `topology/` are examples: two made-up servers, one vSwitch, and the clusters `observability` and `ci`. Replace them with your own. [topology/README.md](../topology/README.md) explains every field and every rule, and `mise run check` checks both.

`tofu/modules/topology/tests/real.tftest.hcl` plans each cluster in `topology/` and asserts a few of its values, such as its hosts and its bridge. Rewrite its runs for your clusters in the same change.

Each cluster's Talos machine configs come from its topology file. Two more places shape them, both explained in [talos/README.md](../talos/README.md):

- **`talos/oidc.yaml`:** set `issuer_url` and `client_id` if you want people to sign in to the clusters' API servers through your identity provider. Left empty, the API servers trust no OIDC tokens. If you set them, also set the two groups in `kubernetes/infrastructure/configs/base/oidc-rbac/clusterrolebindings.yaml` to the group values your provider sends in `groups_claim`, each with the `prefix` in front (`oidc:admin` gets cluster-admin, `oidc:developer` gets read-only). Until then they match only groups literally named `admin` and `developer`.
- **`talos/<cluster>/patches/`:** a cluster's own Talos config patches, for every node, a role, a node pool or one node. Rename the example folders `talos/ci/` and `talos/observability/` with your clusters.

## 4. Set up the cluster roots

Each cluster has an OpenTofu root in `tofu/clusters/<cluster>/`, explained in [tofu/clusters/README.md](../tofu/clusters/README.md). The examples are `ci` and `observability`. For each root:

- **The state bucket:** in `versions.tf`, set the S3 backend's `bucket`, `endpoints`, `region` and the state's `key`. The values shipped are placeholders (`example-tofu-state`, `s3.region-1.example.com`). Any S3-compatible store works, such as AWS S3, MinIO or Hetzner Object Storage. The backend sets no `use_lockfile`, because not every store supports the conditional writes the lock needs.
- **The DNS zone:** `dns.tf` creates the cluster's API name at INWX. Set `dns_zone` to the zone there that holds the cluster's `api_hostname` (from `topology/clusters/<cluster>.yaml`). The zone must already exist at INWX.
- **The INWX credentials** are not in the repo. Export them where you run the wrapper:

  ```
  export INWX_USERNAME=<your INWX user>
  export INWX_PASSWORD=<its password>
  export INWX_SHARED_SECRET=<the TOTP secret, only if the account has two-factor login>
  ```

Then run the root through the wrapper, which decrypts the state passphrase and the bucket's keys for you:

```
scripts/tofu <cluster> init
scripts/tofu <cluster> plan
scripts/tofu <cluster> apply
```

It also needs the cluster's Talos secrets, from which `scripts/talosconfig` mints the client certificate, and `XDG_RUNTIME_DIR` on tmpfs (step 7 of section 2).

### Using another DNS provider

`dns.tf` is the only DNS code in a root: the `cluster` module outputs the records it needs (`dns_records`), and `dns.tf` creates them. To use another provider, replace `dns.tf` and the provider's entry in `required_providers` in `versions.tf`. Nothing in `tofu/modules/` changes. Each entry of `dns_records` is `{name, type, value, ttl}`, with `name` a fully qualified name.

An example for AWS Route 53, written from the AWS provider's documentation and not run:

```hcl
# This file is the root's DNS: replace it to use another provider.

variable "dns_zone_id" {
  description = "The ID of the Route 53 hosted zone that holds the cluster's API name."
  type        = string
}

provider "aws" {
  region = "us-east-1"
}

resource "aws_route53_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : "${r.name} ${r.type}" => r }

  zone_id = var.dns_zone_id
  name    = each.value.name
  type    = each.value.type
  ttl     = each.value.ttl
  records = [each.value.value]
}
```

And in `versions.tf`, in place of the `inwx` entry:

```hcl
aws = {
  source  = "hashicorp/aws"
  version = "<a release you have pinned>"
}
```

The wrapper exports the state bucket's keys as `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, the variables the AWS provider reads too. If the bucket and Route 53 are different accounts, give the provider its own `access_key` and `secret_key` arguments, from variables. Then run `tofu init -backend=false` and `tofu providers lock` in the root, and commit the new lock file.

## 5. Set up what Flux syncs

Each cluster runs Flux, which applies `kubernetes/` from your repository. [kubernetes/clusters/README.md](../kubernetes/clusters/README.md) explains how the cluster folders are built.

- **The repository Flux syncs from:** in `kubernetes/clusters/base/flux-system/flux-instance.yaml`, change `spec.sync.url` to your own repository's URL. It is the one place: every cluster reads it from there. Flux follows the branch `main`.
- **Each cluster's generated files:** `kubernetes/clusters/<cluster>/cluster-vars.yaml` and `lb-pools.yaml` come from the cluster's topology file and its vSwitch file. Run `scripts/render-cluster-vars <cluster>` for each cluster after you change its name, its `id` or its vSwitch addresses, and commit the result. The `cluster-vars` check fails while they are out of date.
- **A cluster's overlays:** for each cluster in `topology/clusters/`, `kubernetes/clusters/<cluster>/` and the three overlays its paths name (`kubernetes/infrastructure/controllers/<cluster>/`, `kubernetes/infrastructure/configs/<cluster>/` and `kubernetes/apps/<cluster>/`) must exist. When you rename an example cluster, rename its folders.

## 6. Bootstrap a cluster

Flux can't install itself, and nothing schedules on a new cluster until it has a network. `scripts/cluster-bootstrap` does the three things in between, once per cluster. Run it after `scripts/tofu <cluster> apply` has made the cluster, once what Flux syncs (section 5) is pushed to GitHub. The Git host is GitHub: Flux fetches your repository over SSH with a deploy key, and `scripts/known_hosts.github` holds GitHub's host keys.

1. **Make the deploy key,** with your age key in place and `XDG_RUNTIME_DIR` on tmpfs:

   ```
   scripts/deploy-key-init <cluster>
   ```

   It stores the private key in `talos/<cluster>/bootstrap.sops.yaml`, which only admins can decrypt (run `scripts/cluster-key-init <cluster>` first, section 2), and prints the public key. Commit the file.

2. **Add the public key to your GitHub repository** (Settings, Deploy keys) with the title `flux-<cluster>` and *Allow write access* left off: Flux only reads.

3. **Run the bootstrap:**

   ```
   scripts/cluster-bootstrap <cluster>
   ```

   It needs `kubectl`, `helm`, `flux`, `kustomize`, `yq` and `sops` from `mise install`, and reaches the API through `scripts/kubeconfig`. It does, in order:

   1. **`cni`:** installs Cilium with the chart version and values Flux will use, waits for the Cilium agents, then for every node of the cluster's topology to register and be Ready.
   2. **`security`:** applies the cluster-wide Cilium policies from `kubernetes/infrastructure/configs/base/security`, which give pods DNS and the API server under default deny.
   3. **`flux`:** installs the Flux Operator, creates the secrets `flux-system` (the deploy key) and `sops-age` (the cluster's age key), and applies the FluxInstance.

   Each step waits for what it needs and prints one line. A re-run changes nothing, and `--only cni|security|flux` runs one step. [design/layout.md](../design/layout.md) section 3.2 explains why they come in this order.

4. **Watch Flux take over.** The FluxInstance syncs `kubernetes/clusters/<cluster>` from the URL in `kubernetes/clusters/base/flux-system/flux-instance.yaml`, and the layers `infra-controllers`, `infra-configs` and `apps` follow. Flux adopts Cilium, the policies and itself:

   ```
   eval "$(scripts/kubeconfig <cluster>)"
   kubectl -n flux-system get kustomizations
   ```

   `infra-controllers` becomes Ready first, then `infra-configs`. If a layer stays unready, `kubectl -n flux-system describe kustomization <name>` says why. A fetch error usually means the deploy key isn't on the repository, or the URL is wrong.

## 7. Say where the servers send their telemetry

Every server runs Alloy, which sends its metrics and logs to the observability cluster's ingest. Ansible reads the address and the password from `ansible/inventory/group_vars/hosts.sops.yaml`:

```
mkdir -p ansible/inventory/group_vars
cat > ansible/inventory/group_vars/hosts.sops.yaml <<'VARS'
alloy_ingest_url_unencrypted: https://observability.infra.example.com
alloy_ingest_password: <the password>
VARS
sops encrypt --in-place ansible/inventory/group_vars/hosts.sops.yaml
```

- **`alloy_ingest_url_unencrypted`** is the name your observability cluster's ingest answers on: pick it under a domain you control. SOPS leaves a key that ends in `_unencrypted` readable, so the address shows in a diff.
- **`alloy_ingest_password`** is the one password all servers share, which the ingest expects for the user `hosts`.
- Change the file later with `sops edit`, never in an editor: the file's integrity check covers the readable value too, and a hand edit makes the file unreadable.

## 8. Find a server

If you rent servers at Hetzner, [`scripts/hetzner-auction-watch`](hetzner-auction-watch.md) alerts when the Server Auction lists one that is good value by your own measure.
