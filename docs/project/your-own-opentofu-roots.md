# Your own OpenTofu roots

A folder of your own under `tofu/`, such as `tofu/dns/`, is an OpenTofu root beside the [clusters' roots](opentofu.md). `autark8s tofu` wraps `tofu` and runs it in that root, setting up the state's encryption and the state bucket:

```sh
autark8s tofu dns -- init
autark8s tofu dns -- plan
```

- **The arguments after `--` are tofu's,** and the command exits with tofu's own code. A path in them is relative to the root's folder.
- **Run `-- init` first** in a new root: the command never does it for you.
- **State and plans are always encrypted.** The command refuses a root with no `state.sops.yaml`. Run `tofu` through it, never directly.

## What the root needs

- **Your `.tf` files,** with the backend block among them: the bucket, its endpoint and region, and a state key no other root uses. `autark8s` supplies only the credentials and the encryption.
- **`state.sops.yaml`,** with the passphrase that encrypts the state and plans. Make the file, then fill in a random passphrase, one line of at least 16 characters, with the `sops edit` command it prints, and commit it. A lost passphrase loses the state.

  ```sh
  autark8s-secret-skeleton tofu/dns/state.sops.yaml passphrase
  ```

- **`backend.sops.yaml`,** with the state bucket's keys, when the bucket needs them. They reach `tofu` as `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, so an AWS provider in the root uses them too unless you give it its own.

  ```sh
  autark8s-secret-skeleton tofu/dns/backend.sops.yaml access_key_id secret_access_key
  ```

`tofu/modules/` is for modules: the command refuses to run there, and anywhere outside `tofu/`.

## A cluster's root

`autark8s tofu clusters/<cluster>` and `autark8s cluster tofu <cluster>` are the same command. When the project has `topology/clusters/<cluster>.yaml`, it also makes a Talos client certificate, valid 2 hours. For the daily work on a cluster, use [`autark8s cluster sync`](opentofu.md#running-a-root).
