# Decisions

## The order

### v0.3 waits for the snapshots

- **Decided (maintainer, 2026-12-31):** v0.3 is tagged with automated backups in it, and once the new day-2 commands ran live on a dev build and on a candidate ([v0.3 checklist](https://github.com/a-h-i/autark8s/issues/1707)).

### The restore command comes right after `take` and `decrypt`

- **Decided (maintainer, 2026-12-31):** `cluster snapshot restore` is iteration 2, not a candidate for the walk of the runbooks.
- **Why:** a plain restore leaves the kubelets and Cilium on state that is gone, `talosctl` starts an empty etcd without a file and hides that etcd refused one ([findings](findings.md#talosctl-bootstrap---recover-from)). A command prevents all three.

### A walk of the runbooks closes the work

- **Decided (maintainer, 2026-12-30):** the last iteration walks the runbooks, checks that they are consistent, and reworks or adds commands where that makes them more convenient for an adopter.

## The commands

### `take` and `decrypt` are in the first version

- **Decided (maintainer, 2026-12-30):** both are built, and first.
- **Why:** they are thin calls to tools we already ship, and turn a procedure of four steps into one command. The schedule does not wait long for them.
- **Rejected:** leaving them out, because a job made from the CronJob can take a snapshot by hand and `age` with `zstd` can open one.

### The revision is raised by `restore`, to the current time

- **Decided (maintainer, 2026-12-31):** the restore raises it, not `take` or `decrypt`. It goes to the node's time in milliseconds.
- **Why:** a raised file is good for one restore ([findings](findings.md#raising-the-revision)), and a snapshot that is kept stays as etcd wrote it.
- **Rejected:** a fixed step, which fails at the second restore; and a counter, which would have to survive the loss that the restore is for.
- **Goes away** if Talos raises the revision itself ([asked for](https://github.com/siderolabs/talos/issues/15440)).

### The pages keep both restarts until the command exists

- **Decided (maintainer, 2026-12-31):** the restarts of the kubelet and Cilium leave the pages with the command, and only once the maintainer approves it.
- **Why:** several control planes have not been run.

### The tests cover how we call the tools

- **Decided (maintainer, 2026-12-30):** tests check our arguments, exit codes and cleanup, and one live round trip shows the whole. None checks that age or zstd works.

## The file

### `take` writes a temporary file, and does not stream

- **Decided (maintainer, 2026-12-30):** `talosctl` writes the snapshot to a temporary file and checks it; then it is compressed and encrypted.
- **Why:** `talosctl` can't write to stdout ([findings](findings.md#talosctl-etcd-snapshot)), and a stream would upload a snapshot before anything had checked it.

### The temporary file is not handled as a decrypted secret

- **Decided (maintainer, 2026-12-30):** it is an ordinary file that only its owner can read, not one kept in memory.
- **Why:** Secrets are ciphertext in etcd, and so in a snapshot ([findings](findings.md#what-a-snapshot-holds)).
- **Still encrypted with age when it is kept or uploaded:** the other objects are readable, and `talos-backup` encrypts by default.

### One format for both ways of taking a snapshot

- **Decided (maintainer, 2026-12-30):** `<cluster>-<time>.snap.zst.age`, as `talos-backup` names it.
- **Why:** `decrypt` and the restore runbook then work however the snapshot was taken.
