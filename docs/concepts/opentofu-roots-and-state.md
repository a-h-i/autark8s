# OpenTofu roots and state

OpenTofu creates a cluster's VMs and boots Talos on them. [design/opentofu.md](../../design/opentofu.md) says why autark8s uses OpenTofu and not Terraform.

## One root per cluster

- A root is a folder, `tofu/clusters/<cluster>/`, that holds one cluster. Its files are thin: the work is in the platform's modules, which the root takes by release.
- `autark8s cluster add <cluster>` makes it, with the rest of the cluster. It refuses a cluster that has any part already.
- Applying a root changes that cluster and no other.

## State

State is OpenTofu's record of what it made. It lives in an S3-compatible bucket, one object per root. Each root names its bucket; the first `autark8s cluster add` makes its bucket the project's default, `state.default` in `autark8s.yaml`, which a later cluster takes.

State holds the cluster's keys. So OpenTofu encrypts it, and every plan, on your machine, before it reaches the bucket ([design/secrets.md](../../design/secrets.md#5-opentofu-state)).

- **The state passphrase** is in `tofu/clusters/<cluster>/state.sops.yaml`, made by `autark8s cluster add`. Commit it. A lost passphrase loses the state, and no command replaces the file.
- **The bucket's keys** are in `backend.sops.yaml`, when the store needs them.

## Running OpenTofu

`autark8s cluster sync <cluster>` plans a root, lists what the plan does and applies it on your yes. With `--verbose` it shows the whole plan too. Run any other `tofu` command through `cluster tofu`, never directly:

```sh
autark8s cluster tofu <cluster> -- plan
```

Both decrypt the passphrase and the bucket's keys, turn on state and plan encryption, and—for commands that evaluate config—mint a Talos client certificate valid for 2 hours. With `cluster tofu`, anything after `--` goes to `tofu`. They need your age key and, on Linux, `XDG_RUNTIME_DIR` in memory; on macOS `autark8s` makes a RAM disk ([secrets](secrets.md)).

## Where to go next

- [OpenTofu](../project/opentofu.md): the root's files, the credentials and the DNS provider.
- [Your own OpenTofu roots](../project/your-own-opentofu-roots.md): a root for something other than a cluster, with the same encryption and state bucket.
- [Creating a cluster](../runbooks/create-a-cluster.md): the apply, in order.
