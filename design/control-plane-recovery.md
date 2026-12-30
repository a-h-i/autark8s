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

## A dead host leaves through a command

`autark8s host remove` takes a host that is gone for good out of the project and out of each cluster's state. By hand it was a `tofu state rm`, typed on a bad day, with nothing checking the name.

- **It builds nothing.** `cluster sync` does that afterwards, and shows its plan as always.
- **Where each VM goes is the operator's choice:** to another host, or dropped when no host has room.
- **It can't tell a dead host from one that is only cut off.** It refuses a host that answers, and otherwise asks.
- **Turned down:** one new host for all VMs, which may not have room for them, and an option of `cluster sync`, which would put a rare and dangerous step in the command run every day.

## Cases without steps

The pages stop the reader here, and say what to keep:

- **A control plane that is left alone and has restarted.** The snapshot command hung there. Only a copy of etcd's `db` file worked, and nothing verifies such a copy.
- **One left with an empty or broken etcd, a snapshot, and a lost one's host that is gone for good.**
- **The cluster's Talos secrets are lost.** The cluster can't be recovered, only created again.
