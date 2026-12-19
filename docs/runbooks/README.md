# Runbooks

One per goal: the path to it. A runbook opens with its goal and what triggers it, and builds on the [procedures](../procedures/README.md) it shares with the others. [runbook-writing-guide.md](../contributing/runbook-writing-guide.md) says what makes a goal. To turn a copy of the repo into your own, start with [the quickstart](../quickstart.md); the runbooks assume it is done.

| Runbook                                                                      | Goal                                                                                               |
| ---------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| [set-up-a-workstation.md](set-up-a-workstation.md)                           | A person can work on the project's repository from their machine, with the access their role needs |
| [create-a-cluster.md](create-a-cluster.md)                                   | A new cluster that Flux manages                                                                    |
| [add-a-host-to-a-cluster.md](add-a-host-to-a-cluster.md)                     | An existing cluster has VMs on one more host                                                       |
| [add-an-app.md](add-an-app.md)                                               | An app runs on a cluster, reachable by those who use it and by nothing else                        |
| [add-an-observability-tenant.md](add-an-observability-tenant.md)             | A writer sends its metrics and logs to its own tenant in the observability cluster                 |
| [connect-grafana-to-the-dashboards.md](connect-grafana-to-the-dashboards.md) | Grafana shows the repo's dashboards, and a dashboard saved in Grafana comes back as a pull request |
| [update-a-project.md](update-a-project.md)                                   | The project, its clusters and its hosts run a newer release of autark8s                            |
| [move-a-cluster-off-dns-tf.md](move-a-cluster-off-dns-tf.md)                 | A cluster's DNS is made by `cluster sync`, with no `dns.tf` and no zone recreated                  |
