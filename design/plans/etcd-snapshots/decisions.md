# Decisions

## The order

### A walk of the runbooks closes the work

- **Decided (maintainer, 2026-12-30):** the last iteration walks the runbooks, checks that they are consistent, and reworks or adds commands where that makes them more convenient for an adopter.

## The commands

### The pages keep both restarts until the command exists

- **Decided (maintainer, 2026-12-31):** the restarts of the kubelet and Cilium leave the pages with the command, and only once the maintainer approves it.
- **Why:** several control planes have not been run.

### `take` does not upload

- **Decided (maintainer, 2026-12-31):** only the schedule uploads.
- **Why:** only the schedule takes away the need to remember, and `talos-backup` uploads by itself. The CLI then needs no S3 client and not the bucket's credential.
- **Rejected:** an upload from `take`, for a snapshot off the hosts before risky work: the scheduled job can be run by hand.

### `etcd.backups` holds the schedule and the store, in the cluster's topology file

- **Decided (maintainer, 2026-12-31):** `schedule`, and `s3` with the same `bucket`, `endpoint` and `region` as `state.default`.
- **Rejected:** the store once in `autark8s.yaml`, which splits one setting over two files; and a component like OpenBao's, where the Talos document would be kept in step by hand.

### The tests cover how we call the tools

- **Decided (maintainer, 2026-12-30):** tests check our arguments, exit codes and cleanup, and one live round trip shows the whole. None checks that age or zstd works.

## The file

### One format for both ways of taking a snapshot

- **Decided (maintainer, 2026-12-30):** `<cluster>-<time>.snap.zst.age`, as `talos-backup` names it.
- **Why:** `decrypt` and the restore runbook then work however the snapshot was taken.
