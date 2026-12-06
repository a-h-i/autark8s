# Runbooks

One per goal: the path to it. A runbook opens with its goal and what triggers it, and builds on the [procedures](../procedures/README.md) it shares with the others. [runbook-writing-guide.md](../runbook-writing-guide.md) says what makes a goal. To turn a copy of the repo into your own, start with [getting started](../getting-started.md); the runbooks assume it is done.

| Runbook                                                                      | Goal                                                                                               |
| ---------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| [set-up-a-workstation.md](set-up-a-workstation.md)                           | A person can work on the repo from their machine, with the access their role needs                 |
| [create-a-cluster.md](create-a-cluster.md)                                   | A new cluster that Flux manages                                                                    |
| [add-a-host-to-a-cluster.md](add-a-host-to-a-cluster.md)                     | An existing cluster has VMs on one more host                                                       |
| [add-an-app.md](add-an-app.md)                                               | An app runs on a cluster, reachable by those who use it and by nothing else                        |
| [add-an-observability-tenant.md](add-an-observability-tenant.md)             | A writer sends its metrics and logs to its own tenant in the observability cluster                 |
| [connect-grafana-to-the-dashboards.md](connect-grafana-to-the-dashboards.md) | Grafana shows the repo's dashboards, and a dashboard saved in Grafana comes back as a pull request |
| [cut-a-release.md](cut-a-release.md)                                         | A tag marks a release, with notes on what changed in it and which pins moved                       |
| [recreate-a-cluster.md](recreate-a-cluster.md)                               | A cluster that existed runs again from nothing, with its data back (no steps recorded)             |
| [recreate-a-host.md](recreate-a-host.md)                                     | A host that runs clusters' VMs has a fresh system and is back in service (no steps recorded)       |
| [retire-a-host.md](retire-a-host.md)                                         | A host holds none of your data and is out of the repo (no steps recorded)                          |
