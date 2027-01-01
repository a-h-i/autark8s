# A control plane's VM is stopped

For a control plane whose VM is `shut off`, on a host that answers. If its disk is whole, starting the VM brings the control plane back and you lose nothing.

- **Don't run `talosctl bootstrap`,** even where a node's log asks for it: it can start an empty cluster beside your data. Follow the steps below instead.
- **Don't reboot the host** before you have decided: leave it running, because the VM starts again with it, also one that was shut off by hand.

**If you don't see what a step says, stop there.** Start and turn off nothing, and keep every VM, disk and snapshot. Stay logged in: a logout can delete a snapshot in the runtime folder. If you are still in step 1 or 2, go back to [a control plane has failed](control-plane-failed.md) and answer its questions again. If they lead you back here, or from step 3 on, there are no steps for your case yet: leave everything as it is.

`<vm>` is the stopped control plane, `<host>` its host and `<ip>` a control plane's address, `10.32.<id>.<ip_last_octet>`, all from `topology/clusters/<cluster>.yaml`. If the host's name doesn't resolve, use the `address` in its own file, `topology/hosts/<host>.yaml`.

## 1. Has a recovery begun since it stopped?

If one has, the old VM can bring the old cluster back beside the new one, and writes are lost.

**Ask everyone who can run a recovery,** and have them begin none until you are done. If one has begun, or you can't be sure, stop, whatever the cluster says below: keep `<vm>` off, and keep its disk. A `cluster sync` would start it: answer no when its list says `START <vm> on <host>`. There are no steps yet for a control plane that was off during a recovery.

Open the shell from [a control plane has failed](control-plane-failed.md#1-does-etcd-name-a-leader): this step and step 4 use it. Then ask each control plane that runs. If none does, go to step 2.

```sh
talosctl -n <ip> service etcd
```

```sh
talosctl -n <ip> get etcdmembershipstatus
```

On Talos 1.14 this prints an error, which is expected.

```sh
talosctl -n <ip> etcd status
```

```sh
talosctl -n <ip> etcd members
```

The first line here that fits any of them is yours:

1. **`PHASE` is `joining`, or on Talos 1.14 `STATE` is `Preparing`:** its etcd has no data, so a recovery may have begun. Don't start `<vm>`, and keep its disk: there are no steps for this yet.
2. **Different nonzero IDs under `LEADER`, still there after a minute:** two clusters may run at once. Don't start `<vm>`, and go to [an old VM came back](#an-old-vm-came-back).
3. **A nonzero ID under `LEADER`, and `<vm>` is not among the members:** the cluster went on without it. Don't start `<vm>`, and keep its disk: there are no steps for this yet.
4. **A timeout or another error from a running control plane (other than `etcdserver: no leader`, or `get etcdmembershipstatus` on Talos 1.14), still there after a minute:** it can't show that `<vm>` is still a member. Don't start `<vm>`, and stop as above.
5. **The same nonzero ID under `LEADER`, and `<vm>` is among the members:** go on.
6. **`etcdserver: no leader`, or all zeros under `LEADER`:** the cluster can't tell you. Go on.

## 2. Look at why it stopped

You may not find out, and you don't have to.

```sh
ssh root@<host> "grep -a 'shutting down' /var/log/libvirt/qemu/<vm>.log | tail -n 1"
```

If it says `reason=crashed`, check whether the host ran out of memory:

```sh
ssh root@<host> "journalctl -k | grep -E 'Out of memory|oom-kill'"
```

- **`reason=shutdown` or `reason=destroyed`:** someone, or the host, stopped it. If it was on purpose, ask them first.
- **`reason=crashed`:** its process on the host died. If the second command names `qemu-kvm`, the host may have run out of memory: make room before you start it. That is a clue, not the cause: it covers every VM since the host's last boot.
- **The host's journal lasts until its next reboot.** Where the project has observability, Loki keeps it.

## 3. Start it

With several stopped, do steps 1 and 2 for each, then start them all:

```sh
ssh root@<host> virsh start <vm>
```

- Expected: `Domain '<vm>' started`.

## 4. Check that etcd is whole

Ask every control plane, and again for a few minutes (`<ip>,...` is each control plane's `<ip>`, separated by commas):

```sh
talosctl -n <ip>,... etcd status
```

- Expected: a line for each, all with the same nonzero ID under `LEADER` and nothing under `ERRORS`.

Then check the members:

```sh
talosctl -n <ip> etcd members
```

- Expected: every control plane is listed, with `LEARNER` `false`. Then the cluster is back: `eval "$(autark8s cluster kubeconfig <cluster>)"`, and `kubectl get nodes` shows every node `Ready` within a few minutes.
- **The VM you started waits for `talosctl bootstrap`, or its etcd still has no data, as the first line of [step 1](#1-has-a-recovery-begun-since-it-stopped) says** (check with `talosctl -n <ip> service etcd` and `get etcdmembershipstatus` from step 1 if it isn't listed): stop here, even if the others name a leader. Don't bootstrap it, with or without a snapshot. Leave the VM as it is, and keep its disk and every snapshot: there are no steps for this yet.
- **Different nonzero IDs under `LEADER`:** go to [an old VM came back](#an-old-vm-came-back).
- **Still `no leader`:** go to [several are lost](control-plane-failed.md#several-are-lost), which leads to the page that saves the state you have.
- **One is still missing:** start no VM again, also not one that has stopped again. Look at its VM's state with the command of [question 2](control-plane-failed.md#2-is-its-vm-still-there), and do nothing else from there. If the VM is gone and all the others name the same leader, go to [replace a control plane while etcd has quorum](../runbooks/control-plane-failure/replace-a-control-plane-while-etcd-has-quorum.md). Anything else: stop here, and keep every VM, disk and snapshot. There are no steps for this yet.

## An old VM came back

Control planes that were off during a recovery still hold the old cluster's data. When enough of them start, they bring the old cluster back beside the recovered one, each cluster with its own leader.

- **Stop writing to the cluster.**
- **Never turn off a VM that a recovery was run on:** leave it running. It can be as old as the others, and the only one with the recovered state.
- **Before you turn off another, ask everyone who can run a recovery:** more than one may have run one. Turn it off only if they, or their record, confirm that this VM, on this host, was not recovered and has not joined the recovered cluster since. If you can't establish that, turn none off, and keep them all as they are: there are no steps for this yet.

`virsh destroy` turns the VM off and keeps its disk. A reboot of the host starts it again.

```sh
ssh root@<host> virsh destroy <vm>
```

- Expected: `Domain '<vm>' destroyed`.

Then start nothing, and keep every VM and disk: each cluster may hold writes that the other doesn't. There are no steps yet for judging whose data is right.
