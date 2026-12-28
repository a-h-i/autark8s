# Runbooks

One per goal: the path to it. A runbook opens with its goal and what triggers it, and builds on the [procedures](../procedures/README.md) it shares with the others. To create a project and your first cluster, start with [the quickstart](../quickstart.md); all but the first three below assume it is done.

| Runbook                                                                          | Goal                                                                                                          |
| -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| [set-up-a-workstation.md](set-up-a-workstation.md)                               | A person can work on the project's repository from their machine, with the access their role needs            |
| [try-on-your-own-machine.md](try-on-your-own-machine.md)                         | The quickstart on your own Linux machine, with nothing rented                                                 |
| [start-with-several-servers.md](start-with-several-servers.md)                   | A first cluster whose nodes run on two or more servers                                                        |
| [create-a-cluster.md](create-a-cluster.md)                                       | A new cluster that Flux manages                                                                               |
| [add-a-host-to-a-cluster.md](add-a-host-to-a-cluster.md)                         | An existing cluster has VMs on one more host                                                                  |
| [retire-a-host.md](retire-a-host.md)                                             | A host holds none of your data, nothing in the project names it, and it is cancelled                          |
| [remove-a-host-that-is-gone-for-good.md](remove-a-host-that-is-gone-for-good.md) | A server that never starts again is out of the project, and its clusters are whole on the hosts that are left |
| [add-an-app.md](add-an-app.md)                                                   | An app runs on a cluster, reachable by those who use it and by nothing else                                   |
| [add-an-observability-tenant.md](add-an-observability-tenant.md)                 | A writer sends its metrics and logs to its own tenant in the observability cluster                            |
| [update-a-project.md](update-a-project.md)                                       | The project, its clusters and its hosts run a newer release of autark8s                                       |
| [move-a-cluster-off-dns-tf.md](move-a-cluster-off-dns-tf.md)                     | A cluster's DNS is made by `cluster sync`, with no `dns.tf` and no zone recreated                             |
| [move-a-control-plane.md](move-a-control-plane.md)                               | A cluster with one control plane or three has one of them on another host, and the old VM is gone             |

## When a control plane has failed

Don't choose from this list: start at [a control plane has failed](../troubleshooting/control-plane-failed.md), which asks what is left and sends you to the right one.

| Runbook                                                                                                | Goal                                                                                                                        |
| ------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------- |
| [replace-a-control-plane-while-etcd-has-quorum.md](replace-a-control-plane-while-etcd-has-quorum.md)   | A cluster with three control planes that lost one control plane's VM has three again                                        |
| [restore-etcd-after-quorum-is-lost.md](restore-etcd-after-quorum-is-lost.md)                           | A cluster with one control plane has the state of its last snapshot back                                                    |
| [recover-every-control-plane-with-a-snapshot.md](recover-every-control-plane-with-a-snapshot.md)       | A cluster with one control plane, whose VM and volumes are gone, has it again with its last snapshot's state                |
| [recover-every-control-plane-without-a-snapshot.md](recover-every-control-plane-without-a-snapshot.md) | A cluster with one control plane, whose VM and volumes are gone and which has no snapshot, is usable again from the project |

> **Disaster-recovery runbooks:** Runbooks for recreating a host, recreating a cluster, and restoring OpenBao exist in the `autark8s` repository as drafts and are withheld from the published docs until each procedure has been verified on a live run.
