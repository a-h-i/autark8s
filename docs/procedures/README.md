# Procedures

Steps that several runbooks share, each written once. A procedure does one thing to one thing, says what it needs and what it leaves, and can be followed by itself. [runbook-writing-guide.md](../runbook-writing-guide.md) says when a step belongs here.

| Procedure | Does | Leaves |
|---|---|---|
| [describe-a-host.md](describe-a-host.md) | Reads a host's hardware and writes its host file | A host file and a passphrase, committed |
| [add-an-admin.md](add-an-admin.md) | Adds a person to those who can decrypt every secret and log in to the hosts | Every encrypted file readable by the new admin |
| [put-a-cluster-on-a-vswitch.md](put-a-cluster-on-a-vswitch.md) | Connects a cluster's hosts through a Hetzner vSwitch | The vSwitch file, and the hosts on the vSwitch |
| [install-a-host.md](install-a-host.md) | Installs a host from its host file and sets it up | A running host, ready for VMs |
| [upgrade-talos.md](upgrade-talos.md) | Upgrades a cluster's nodes to a newer Talos, one node at a time | Every node on the new Talos, Ready and schedulable |
| [update-a-host.md](update-a-host.md) | Updates every package on a host and reboots it | The host on the latest packages |
| [replace-a-mirrored-drive.md](replace-a-mirrored-drive.md) | Gives a mirrored host a new drive in place of a failed one, and rebuilds its arrays | Every array whole, the boot loader on both drives, the host file naming the new drive |
| [reach-the-api-through-another-host.md](reach-the-api-through-another-host.md) | Reaches a cluster's API through the host of another control plane, while the host its name points at is down. Untested | `kubectl` working against that control plane |
| [change-statefulset-volume-claims.md](change-statefulset-volume-claims.md) | Recreates a chart's StatefulSet whose volume claims changed, and moves its pods to the new volumes | The pods on their new volumes, the old claims deleted |
