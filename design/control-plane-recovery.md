# Recovering a control plane

Why the recovery pages are cut the way they are. The steps are in [a control plane has failed](../docs/troubleshooting/control-plane-failed.md) and the runbooks it leads to, the rules for writing them in [the runbook guide](../docs/contributing/runbook-writing-guide.md#recovery-pages), and what each stage ran in [dev-platform-tests.md](../docs/contributing/dev-platform-tests.md).

## A page is for a case, not for a number of control planes

What is left of etcd decides the recovery, however many control planes the cluster had:

| What is left                                             | The recovery                             | What is lost                                          |
| -------------------------------------------------------- | ---------------------------------------- | ----------------------------------------------------- |
| etcd has quorum                                          | Replace the lost control plane           | Nothing                                               |
| The stopped control planes still have their VM and disks | Start them                               | Nothing                                               |
| One runs, without quorum                                 | Restore etcd on it, from its own state   | Nothing in our runs; its last writes could be missing |
| None, or one whose etcd is empty or broken; a snapshot   | Restore the snapshot                     | What changed since the snapshot                       |
| The same, without a snapshot                             | Start an empty etcd and let Flux fill it | What only etcd held                                   |

- **Each case has its own runbook,** and steps that two of them share are a procedure. One page for all would make a reader in an outage choose at every step.
- **Starting comes before restoring.** It loses nothing, and it is the likeliest case.

## What the pages protect against

- **A lost control plane that comes back after a recovery.** It still has the old etcd. Two that did formed the old cluster again behind the same API name, while every node was `Ready` and `cluster sync` reported no changes. So a page goes on only when the lost ones can't start again.
- **A plain `talosctl bootstrap` beside a survivor.** It starts an empty cluster that looks healthy, and the survivor's data is no longer used.
- **A wipe of the only good copy.** Nobody has checked whether a survivor can lag behind, or how to tell which of several disks is newest. So a control plane that can't be started is never deleted on a page's word.
- **A sync that brings more than the recovery.** `cluster sync` applies the whole project. The replace page therefore goes on only when the project is what was last applied, and treats a failed apply as a stop, since nobody has judged a retry's plan.

## A snapshot is checked before anything is wiped

`autark8s cluster snapshot take`, `decrypt` and `verify` make, open and check the file that a restore depends on. What they do is in [their reference](../docs/cli/autark8s.md); here is why.

**The file** is `<cluster>-<time>.snap.zst.age`, the name and format of [talos-backup](https://github.com/siderolabs/talos-backup), so a snapshot opens the same way however it was taken.

- **It is encrypted to every admin,** though [a cluster's Secrets are ciphertext in etcd](secrets.md): everything else in a snapshot can be read. Admins can have classic and post-quantum age keys side by side. `age` refuses to mix them, so each is wrapped to look alike, and the file is as strong as the weakest key.
- **A plain copy exists only in a folder its owner alone can read,** while a command runs. It is an ordinary file and not kept in memory, for the same reason: it holds no readable Secret.
- **`decrypt` keeps the cluster and the time in the name,** since nothing in a snapshot says when it was taken.

**`take` asks for the leader.** Another member can be behind, above all one that was just added, so it is second choice. An etcd without a leader can hold old state, so only `--node` takes that. Every request goes through the hosts' API proxy and names one control plane with `--nodes`. Without that, the status and the snapshot could come from two different ones. Without `--node`, it asks every control plane for its status, each at its own address, then saves from the one it chose. It ends when the snapshot stops growing, not after a fixed time, so that a large one isn't cut off. `talosctl` doesn't compare the SHA-256 that etcd puts at a snapshot's end, and can leave a bad file at the final path, so `take` compares it, and the file gets its name last.

**`verify` says yes only to what it has seen for itself:**

- **The file is whole:** its SHA-256 matches, and etcd's own library finds the database consistent. On some databases that were damaged before etcd added the checksum, that library crashes the command: it exits non-zero, so nothing after `&&` runs. An ordinary Go panic still runs `defer os.RemoveAll(folder)` and removes the plain copy in `TMPDIR` (and bbolt recovers ordinary panics in its integrity check so `Read` returns an error), but a memory fault on a damaged page reference or element count skips deferred calls and leaves a readable copy in `TMPDIR` (in `autark8s-snapshot-*`).
- **It is this cluster's:** a Secret in it, one that exists at its last revision, opens with the encryption key in `talos/<cluster>/secrets.sops.yaml`. Without that key a restore is worth nothing. The name and ID in Cilium's settings are only shown, also when they differ from the topology file's, because two projects can share them. Two clusters made from one copy of the Talos secrets have the same key too, so `verify` takes either's snapshot for the other: it can be restored there, and nothing tells them apart. The Kubernetes CA was turned down: a cluster whose CA was rotated would be refused its own older snapshots.
- **What it can't tell, it refuses:** a snapshot without a Secret, or a cluster whose secrets have only the older `aescbc` key.
- **The name says what the file is:** an encrypted file that doesn't end in `.snap.zst.age` is refused. The pages go by the name, and would send it to etcd as it is, after the wipe.
- **Only `not whole` and another cluster's key rule a snapshot out.** A missing age key or a full disk says nothing about it, and the page after "no snapshot" starts an empty etcd. So a fault of the machine is never worded as damage.

**The pages put `verify` on the line of the wipe,** with `&&`, besides in step 1. So a variable that isn't set, or one left from another cluster in the same shell, ends at `verify`.

**It uses etcd's Go library,** of the minor version Talos restores with, and not `etcdutl` as a tool each project pins: the tool can't say whose a snapshot is. It adds about 4 MB to the CLI.

## A restore says how it ended

`autark8s cluster snapshot restore` starts etcd from a snapshot on a control plane whose etcd waits. The runbooks bring the control plane to that point: the command wipes nothing and makes no VM.

**`talosctl bootstrap --recover-from` alone hides three things:** it exits 0 for a file that etcd refuses, it starts an empty etcd when the path is empty, and it leaves what kept running on state that is gone. It also asks nothing about the other control planes.

**It goes on only when no other etcd can be there.** Every control plane has to wait for a bootstrap, with its machine stage `running`. An etcd that runs without a leader, or keeps crashing, counts as one with data. A control plane that gives no answer at all may still run etcd, so it has to be named with `--gone`; one that answers in part is never excused. It asks all of them once more after the yes.

**It raises etcd's revision to the node's time in milliseconds,** in its own copy of the snapshot, and marks every earlier revision compacted. A restore puts the revision back, and the API server drops, without an error, every event up to the revision a client last saw: kubelets, Cilium and controllers would then wait for events that never come. A compacted revision makes them read everything again, so nothing is restarted after a restore. `talosctl` alone keeps the snapshot's revision: only there, by hand on Talos 1.14, do the pages restart the kubelets and Cilium.

- **The time, and not a fixed step:** each restore has to end above every revision the cluster ever reached, also when the same snapshot is restored twice. The time does that with nothing to remember, as long as the cluster writes fewer than 1,000 revisions a second on average.
- **The node's time,** which Talos has synchronized before it takes a bootstrap, not the operator's. A clock that isn't after the snapshot is refused.
- **It goes away** if Talos raises the revision itself ([asked for](https://github.com/siderolabs/talos/issues/15440)).

**It reads the outcome from the node, not from `talosctl`'s exit code,** and ends in one of four ways:

- **Nothing changed:** refused before the file was sent, or by the node before it began.
- **etcd runs,** also when the connection broke after the file was sent.
- **etcd refused the file:** the node waits again. Talos keeps showing an old refusal until an etcd starts, followed by the error of its latest try to join. So a refusal counts as new only when its reason differs from the one shown before, or when it stands without such an error.
- **Unknown:** the node can't be asked, sending took 30 minutes, etcd did not start within the five after it, or the command was interrupted after the file was sent. The node may then hold the only copy of the state, so the command says not to restore or wipe again, and names the commands that only look.

**It needs Talos 1.15,** by what the nodes run. Talos 1.14 doesn't say that etcd refused a file, and leaves that file's data in place, so the pages keep the steps by hand for it.

## A dead host leaves through a command

`autark8s host remove` takes a host that is gone for good out of the project and out of each cluster's state. By hand it was a `tofu state rm`, typed on a bad day, with nothing checking the name.

- **It builds nothing.** `cluster sync` does that afterwards, and shows its plan as always.
- **Where each VM goes is the operator's choice:** to another host, or dropped when no host has room.
- **It can't tell a dead host from one that is only cut off.** It refuses a host with VMs that answers; without VMs it warns and asks.
- **Turned down:** one new host for all VMs, which may not have room for them, and an option of `cluster sync`, which would put a rare and dangerous step in the command run every day.

## Cases without steps

The pages stop the reader here, and say what to keep:

- **A control plane that is left alone and has restarted.** The snapshot command hung there. Only a copy of etcd's `db` file worked, and nothing verifies such a copy.
- **One left with an empty or broken etcd, a snapshot, and a lost one's host that is gone for good.**
- **The cluster's Talos secrets are lost.** The cluster can't be recovered, only created again.
