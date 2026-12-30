# When a control plane has failed

Don't choose from this list: start at [a control plane has failed](../../troubleshooting/control-plane-failed.md), which asks what is left and sends you to the right one.

| Runbook                                                                                                | Goal                                                                                               |
| ------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------- |
| [replace-a-control-plane-while-etcd-has-quorum.md](replace-a-control-plane-while-etcd-has-quorum.md)   | A cluster with three control planes that lost one control plane's VM has three again               |
| [restore-etcd-after-quorum-is-lost.md](restore-etcd-after-quorum-is-lost.md)                           | A control plane that still runs has a working etcd again, and the lost ones are made new beside it |
| [recover-every-control-plane-with-a-snapshot.md](recover-every-control-plane-with-a-snapshot.md)       | A cluster that lost every control plane has them again, with its last snapshot's state             |
| [recover-every-control-plane-without-a-snapshot.md](recover-every-control-plane-without-a-snapshot.md) | A cluster that lost every control plane, and has no snapshot, is usable again from the project     |
| [recreate-a-cluster.md](recreate-a-cluster.md)                                                         | A cluster whose state is lost runs again from the project, and its workers keep their disks        |
