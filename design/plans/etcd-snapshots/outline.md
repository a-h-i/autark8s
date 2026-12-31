# Outline

Status: approved 2026-12-30, with the restore command added and the upload from `take` left out 2026-12-31

- **Why:** a snapshot of a cluster's etcd exists only if someone remembered to take it, often on the host that can be lost. A restore goes back no further than that.
- **What changes:** every cluster with a bucket has a recent snapshot off its hosts, with nobody remembering, and a restore leaves no client of the cluster behind on state that is gone.
- **How we'll know:** after the release, a real cluster has a week of scheduled snapshots, and one of them has been restored.
- **Demo moment:** a cluster loses its only control plane, and comes back from last night's snapshot.
- **First version,** in four iterations; the first three each change their own procedures and runbooks:
  1. `autark8s cluster snapshot take`, `decrypt` and `verify`, to and from a local file.
  2. `autark8s cluster snapshot restore`, which raises etcd's revision and says whether etcd took it.
  3. `etcd.backups` in the cluster's topology file, and the schedule from it, through [talos-backup](https://github.com/siderolabs/talos-backup), with an alert when snapshots stop.
  4. A walk of the runbooks as an adopter, and the changes to the commands it shows a need for.
- **When:** for v0.3, as part of day-2 operations. v0.3 waits for it, automated backups included ([decided](https://github.com/a-h-i/autark8s/issues/1029#issuecomment-8248547268)). The live rounds before the tag are in the [v0.3 checklist](https://github.com/a-h-i/autark8s/issues/1707).
- **Not doing:** streaming, an upload from `take`, and a retention of our own (the bucket's lifecycle rules decide). `restore` wipes nothing and makes no VM: the runbooks keep those steps.
- **It fails if** the schedule stops unnoticed, or a snapshot can't be restored.
- **Costly to change later:** the names `etcd.backups` and `cluster snapshot take | decrypt | verify | restore`, and the file format, `<cluster>-<time>.snap.zst.age`.
- **Assuming:**
  - Recipients default to the project's admins, and any valid age recipient is accepted.
  - The bucket's credential is not the state bucket's.
  - `take` writes to the current folder, and the project's `.gitignore` covers `*.snap.zst.age`.
  - `decrypt` compares the snapshot's SHA-256, so it also shows that the file is whole.
