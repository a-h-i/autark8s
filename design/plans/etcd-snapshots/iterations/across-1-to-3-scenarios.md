Status: approved 2026-12-31

# Across iterations 1 to 3 · A scheduled snapshot restores with our commands: scenarios

The maintainer asked for this on 2026-12-31. The iterations are built side by side, and the tests of `verify`, `decrypt` and `restore` use snapshots that the tests make. Only a file that `talos-backup` wrote shows that the parts fit.

It needs `verify` and `decrypt` (1), `restore` (2) and the schedule (3), all from `main`.

1. **A lost cluster comes back from last night's snapshot.** Given a cluster with a schedule, and an object that changed after the last scheduled snapshot, when its only control plane is lost and I download that snapshot, run `verify`, and run `restore` on the encrypted file as it was downloaded, then the cluster is back with the state of the snapshot. Its Secrets can be read, a new pod starts on the worker, and Flux and cert-manager work, with nothing restarted by hand.
2. **The schedule goes on.** Given that restored cluster, when the next run is due, then a new snapshot arrives without a step of mine, and `verify` accepts it.
3. **By hand too.** Given the same downloaded file, when I run `decrypt`, then `verify` accepts the plain file, and it shows the same cluster, revision and time as for the encrypted one.
4. **Either kind of key.** Given a project whose admins have post-quantum keys, and one with classic keys, then `verify` opens the scheduled snapshot of each.
5. **Not another cluster's.** Given two clusters that share a bucket, when I run `verify` or `restore` for one with the other's scheduled snapshot, then it is refused, and nothing is asked of a node.

## How it is shown

A live test of its own on the dev platform, beside `lost` and `survivor` in `tests/e2e`, so that a later version of `talos-backup`, Talos or our commands is run against it again. 5 needs no second cluster: it takes a scheduled snapshot of an earlier run's cluster, or one made with another cluster's keys.

## Not covered

- Several control planes: the live test `lost --three` shows them for `restore`.
