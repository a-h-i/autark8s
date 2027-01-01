# etcd and quorum

A Kubernetes cluster keeps its state in etcd. Quorum is the rule that says how many control planes a cluster can lose before etcd stops.

## etcd

- **It is the cluster's database.** Each Deployment, Secret and node you see with `kubectl` is an entry in etcd. Your apps' own data isn't: that is on their volumes.
- **In autark8s, it runs on every control plane.** Each one is a **member** of etcd and keeps its own copy of the data.
- **A voter** is a member that counts in decisions. **A learner** is a new member that is still copying the data. It becomes a voter when it has caught up.

## Quorum

etcd accepts a change only when more than half of its voters have stored it. That number is the **quorum**.

One voter is the **leader**. Every change goes through it, and it needs the quorum to accept one. When the leader is lost, the others elect a new one, which also takes a quorum.

## Why two of three is the line

```mermaid
flowchart LR
  subgraph q ["Quorum: two of three, so etcd works on"]
    a["Voter 1"] --- b["Voter 2"]
  end
  c["Voter 3, lost"]
  b -.- c
```

| Voters | Quorum | Can lose |
| ------ | ------ | -------- |
| 1      | 1      | none     |
| 2      | 2      | none     |
| 3      | 2      | 1        |
| 4      | 3      | 1        |

- **Three voters, two lost:** one is left, and etcd stops. That one still has data, but may lack the last changes.
- **Two are worse than one.** Losing either stops etcd, and there are two to lose. Run one control plane or three.
- **A lost voter still counts** until it is removed from etcd.

**When moving a control plane to another host, etcd has one voter more.** A cluster with one control plane has two for a while, so losing either stops it. A cluster with three has four, and can still lose one.

## When quorum is lost

- **The Kubernetes API stops working.** Pods that already run keep running.
- **etcd goes on by itself** when enough voters come back.
- **If one doesn't come back,** don't wipe or restore anything yet. See [a control plane has failed](../troubleshooting/control-plane-failed.md).

**Quorum isn't a backup.** A Secret deleted by mistake is gone from every member. Only a snapshot, a copy of etcd's data in one file, still has it. A cluster can [take them on a schedule](../procedures/schedule-etcd-snapshots.md).

## See it on your cluster

Run this in the project's root. `<cp ips>` is the address of every control plane, with commas between them.

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <cp ips> etcd status
```

On a healthy cluster with three control planes, you see for example:

- three lines, one for each control plane;
- the same ID under `LEADER` on each;
- numbers under `RAFT INDEX`, the count of changes, that are close to each other;
- `false` under `LEARNER`, and nothing under `ERRORS`.

You may also see:

- **`etcdserver: no leader`:** the voters are electing a leader, which is short, or quorum is lost. Run it again after a minute.
- **An error or a timeout for one address:** that control plane gave no answer. It says nothing about the others.

Each line is only what that member knows. The same leader on every line is a good sign, not proof that a quorum works right now.

## Where to go next

- [How many control planes to run](../project/topology.md#node_poolspool), and where.
- [Moving a control plane to another host](../runbooks/move-a-control-plane.md).
