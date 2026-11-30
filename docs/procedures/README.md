# Procedures

Steps that several runbooks share, each written once. A procedure does one thing to one thing, says what it needs and what it leaves, and can be followed by itself. [runbook-writing-guide.md](../runbook-writing-guide.md) says when a step belongs here.

| Procedure | Does | Leaves |
|---|---|---|
| [describe-a-server.md](describe-a-server.md) | Reads a server's hardware and writes its host file | A host file and a passphrase, committed |
| [add-an-admin.md](add-an-admin.md) | Adds a person to those who can decrypt every secret and log in to the servers | Every encrypted file readable by the new admin |
| [put-a-cluster-on-a-vswitch.md](put-a-cluster-on-a-vswitch.md) | Connects a cluster's servers through a Hetzner vSwitch | The vSwitch file, and the servers on the vSwitch |
| [install-a-server.md](install-a-server.md) | Installs a server from its host file and sets it up | A running host, ready for VMs |
| [upgrade-talos.md](upgrade-talos.md) | Upgrades a cluster's nodes to a newer Talos, one node at a time | Every node on the new Talos, Ready and schedulable |
| [update-a-server.md](update-a-server.md) | Updates every package on a host and reboots it | The host on the latest packages |
| [change-statefulset-volume-claims.md](change-statefulset-volume-claims.md) | Recreates a chart's StatefulSet whose volume claims changed, and moves its pods to the new volumes | The pods on their new volumes, the old claims deleted |
