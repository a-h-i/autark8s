# Outline

Status: approved 2026-12-30

- **Why:** a snapshot of a cluster's etcd exists only if someone remembered to take it, often on the host that can be lost. A restore goes back no further than that.
- **What changes:** every cluster with a bucket has a recent snapshot off its hosts, with nobody remembering.
- **How we'll know:** after the release, a real cluster has a week of scheduled snapshots, and one of them has been restored.
- **Demo moment:** a cluster loses its only control plane, and comes back from last night's snapshot.
- **First version,** in four iterations; the first three each change their own procedures and runbooks:
  1. `autark8s cluster snapshot take` and `decrypt`, to and from a local file.
  2. `etcd.backups` in the cluster's topology file, and `take` uploads to the bucket.
  3. The schedule, through [talos-backup](https://github.com/siderolabs/talos-backup), with an alert when snapshots stop.
  4. A walk of the runbooks as an adopter, and the changes to the commands it shows a need for.
- **When:** for v0.3, as part of day-2 operations. There is no rush: it waits for the CLI's facade ([design.md](design.md)).
- **Not doing:** streaming, a retention of our own (the bucket's lifecycle rules decide), and a wrapper over `talosctl bootstrap --recover-from`, unless the walk shows that it adds something.
- **It fails if** the schedule stops unnoticed, or a snapshot can't be restored.
- **Costly to change later:** the names `etcd.backups` and `cluster snapshot take | decrypt`, and the file format, `<cluster>-<time>.snap.zst.age`.
- **Assuming:**
  - Recipients default to the project's admins, and any valid age recipient is accepted.
  - The bucket's credential is not the state bucket's.
  - `take` writes to the current folder, and the project's `.gitignore` covers `*.snap.zst.age`.
  - `decrypt` compares the snapshot's SHA-256, so it also shows that the file is whole.
