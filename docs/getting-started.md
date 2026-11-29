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

The cluster keys under `x-cluster-keys` are examples too: each cluster needs a key of its own.

## 3. Describe your servers and clusters

The files under `topology/` are examples: two made-up servers, one vSwitch, and the clusters `observability` and `ci`. Replace them with your own. [topology/README.md](../topology/README.md) explains every field and every rule, and `mise run check` checks both.

`tofu/modules/topology/tests/real.tftest.hcl` plans each cluster in `topology/` and asserts a few of its values, such as its hosts and its bridge. Rewrite its runs for your clusters in the same change.

## 4. Find a server

If you rent servers at Hetzner, [`scripts/hetzner-auction-watch`](hetzner-auction-watch.md) alerts when the Server Auction lists one that is good value by your own measure.
