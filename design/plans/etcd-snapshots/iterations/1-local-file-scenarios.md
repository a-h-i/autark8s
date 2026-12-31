Status: approved 2026-12-31

# 1 · Take, decrypt and verify a local file: scenarios

Outer interface: `autark8s cluster snapshot take <cluster> [--node <name>]`, `decrypt <file>`, `verify <cluster> <file>`.

## Taking one

1. **A snapshot in one command.** Given a healthy cluster, when I run `take`, then a file `<cluster>-<time>.snap.zst.age` is in the current folder, only I can read it, every admin's age key opens it, and I am told its path and which control plane it is from. No unencrypted copy is left.
2. **No snapshot is never mistaken for one.** Given a snapshot that fails, is damaged on the way or is interrupted, when `take` ends, then it says so, fails, and leaves no file, encrypted or not.
3. **An etcd without a leader.** Given a control plane whose etcd has no leader, when I run `take`, then it refuses, says that the state may be old, and names `--node`. When I name that control plane, it saves what is there and says that it had no leader. One that doesn't answer ends in an error within a minute, not in a hang.
4. **Nobody could open it.** Given a project where no admin has an age key, when I run `take`, then it refuses before it asks the cluster.

## Opening one

5. **Back to a plain snapshot.** Given a file from `take`, or one that talos-backup wrote, when I run `decrypt` with the age key that opens the project's secrets, then a plain snapshot is beside it, under the same name without `.zst.age`, that only I can read, and the encrypted file is unchanged. It never replaces a file that is there. Without the right key, or with a damaged file, it fails and leaves nothing.

## Before a wipe

6. **The right one.** Given a whole snapshot of this cluster, encrypted or plain, when I run `verify`, then it succeeds and shows the cluster, the revision and when it was taken, or `unknown` when the name doesn't say. It asks no node, and works with the cluster down. When the snapshot names another cluster or ID than the topology file, it says so, and still succeeds.
7. **A damaged one.** Given a file that was cut short or has one changed byte, encrypted or plain, when I run `verify`, then it fails and says that the file is not whole.
8. **Another cluster's.** Given a whole snapshot of another cluster, when I run `verify`, then it fails and says which cluster it seems to be from, also when both clusters have the same name and ID.
9. **It can't tell.** Given a snapshot without a Secret to try, an empty path, a missing file, or a copy of etcd's own database file, when I run `verify`, then it fails, and says which of these it is.

## The pages

10. **No wipe on an unchecked file.** Given the recovery pages, when I follow one with a file from `take`, then `verify` comes before the wipe and before new VMs, a failure there stops me with nothing changed, and the restore works with the file as the page names it.
11. **Existing projects.** Given a project of an earlier release, when I run `autark8s update`, then Git ignores snapshots, encrypted and plain, and my own lines in `.gitignore` stay.

## Shown live, not by a test

- On the dev platform: `take`, lose the control plane, `verify`, `decrypt`, restore by the page. This also opens a real Talos snapshot's Secret for the first time.
- The live tests without a leader (`survivor`, `quorum`) save their state with `take --node`.

## Not covered

- That age, zstd and `talosctl` work.
- Raising the revision and the restore command: iteration 2.
- A project whose Talos secrets have only the older `aescbc` key: `verify` says that it can't check it.
