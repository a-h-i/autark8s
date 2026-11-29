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

`mise run check-bsd` runs the checks and the script tests again on BSD tools, in a container (podman or docker). A Mac's tools are BSD, so it shows what the scripts do there: run it before you change a script.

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

## 3. Describe your servers and clusters

The files under `topology/` are examples: two made-up servers, one vSwitch, and the clusters `observability` and `ci`. Replace them with your own. [topology/README.md](../topology/README.md) explains every field and every rule, and `mise run check` checks both.

`tofu/modules/topology/tests/real.tftest.hcl` plans each cluster in `topology/` and asserts a few of its values, such as its hosts and its bridge. Rewrite its runs for your clusters in the same change.

Each cluster's Talos machine configs come from its topology file. Two more places shape them, both explained in [talos/README.md](../talos/README.md):

- **`talos/oidc.yaml`:** set `issuer_url` and `client_id` if you want people to sign in to the clusters' API servers through your identity provider. Left empty, the API servers trust no OIDC tokens.
- **`talos/<cluster>/patches/`:** a cluster's own Talos config patches, for every node, a role, a node pool or one node. Rename the example folders `talos/ci/` and `talos/observability/` with your clusters.

## 4. Say where the servers send their telemetry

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

## 5. Find a server

If you rent servers at Hetzner, [`scripts/hetzner-auction-watch`](hetzner-auction-watch.md) alerts when the Server Auction lists one that is good value by your own measure.
