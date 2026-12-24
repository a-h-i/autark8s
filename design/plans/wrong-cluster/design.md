# Design

Status: approved 2026-12-24

The problem is in [#1061](https://github.com/a-h-i/autark8s/issues/1061). Why it is built this way is in [decisions.md](decisions.md).

## Goals

- A command that fails leaves no other cluster in the shell.

## Iterations

### 3. A failed command leaves no other cluster in the shell

[#1061](https://github.com/a-h-i/autark8s/issues/1061), designed when it is reached. What is built keeps open for it:

- A cluster's folder ([secrets](../../secrets.md#1-the-rules)) needs no decryption and no answer from the cluster, so a command that fails later can still name it.
- `cluster kubeconfig` prints one `export` line and `cluster talosconfig` one path, and nothing else on stdout.
- A failed command does not touch the files in the folder. Whether it should is #1061's to say.
- The pages do not take the snapshot's folder from `TALOSCONFIG`, so whatever a failed `cluster talosconfig` leaves there, `/dev/null` included, can't send a snapshot elsewhere.
