# etcd and quorum

Every Kubernetes cluster keeps its state in etcd. Quorum is the rule that says when etcd works, and it decides how many control planes a cluster can lose.

## etcd

- **It is the cluster's database.** Each Deployment, Secret and node you see with `kubectl` is an entry in etcd. The Kubernetes API reads and writes it there.
- **It runs on the control planes,** one copy on each. Each copy is a **member**, and holds all of the data.
- **It doesn't hold your apps' own data.** That is on their volumes.

## Quorum

The members vote. A change counts only when more than half of all members have stored it. That "more than half" is the **quorum**.

- One member is the **leader**. Changes go through it, and the members choose a new one when it is lost.
- With no quorum there is no leader, and etcd stops taking changes. It stops on purpose: two halves that can't see each other could otherwise each go their own way.

## Why two of three is the line

| Members | Quorum | Can lose |
| ------- | ------ | -------- |
| 1       | 1      | none     |
| 2       | 2      | none     |
| 3       | 2      | 1        |
| 4       | 3      | 1        |
| 5       | 3      | 2        |

- **Three members, one lost:** two are left, and two is more than half of three. The cluster works on.
- **Three members, two lost:** one is left, and one is not. etcd stops, though the last member still has the data.
- **Two is worse than one.** Losing either stops etcd, and there are two to lose. So a cluster runs one control plane or three.
- **A lost member still counts** until it is removed from etcd. Three with one lost is still "two of three", not "two of two".

## When quorum is lost

- **The Kubernetes API stops.** `kubectl` gets errors or no answer, and nothing new is scheduled.
- **Pods that already run keep running** on their nodes.
- **When enough members come back, etcd goes on by itself.** A control plane that is only rebooting needs nothing but time.

If one doesn't come back, don't wipe or restore anything yet: [a control plane has failed](../troubleshooting/control-plane-failed.md) says which case you have.

**Quorum isn't a backup.** A Secret deleted by mistake is deleted on every member. Only a snapshot, a copy of etcd's data in one file, holds the earlier state.

## See it on your cluster

`<ip>` is a control plane's address. Write all of them, with commas between them, to see every member:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip>,<ip>,<ip> etcd status
```

- **One line for each member.** A control plane that can't answer gives an error instead.
- **`LEADER`** is the leader's ID, the same on every line. That is a cluster with quorum.
- **`RAFT INDEX`** counts the changes. It differs by no more than a few between the lines.
- **`LEARNER`** is `false`. A new member is a learner for a minute or two: it copies the data, and has no vote yet.
- **`ERRORS`** is empty. `etcdserver: no leader` there means that quorum is lost.

## Where to go next

- [How many control planes to run](../project/topology.md#node_poolspool), and where.
- [Moving a control plane to another host](../runbooks/move-a-control-plane.md): etcd gains a member, then loses one.
- [Talos Linux](talos-linux.md): the system `talosctl` talks to.
