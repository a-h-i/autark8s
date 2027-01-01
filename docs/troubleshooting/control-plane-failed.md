# A control plane has failed

For a cluster whose API doesn't answer, or with a control plane that is down. There is time to run these read-only checks: nothing gets worse while you look.

**Until these questions send you to a runbook,** don't reset, wipe, reboot or bootstrap a control plane, even where a node's log asks for `talosctl bootstrap`. Answer no when `autark8s cluster sync` asks, and stay logged in: a logout or a reboot can delete a snapshot in the runtime folder.

```mermaid
flowchart TB
  q1("1. Does etcd name a leader?")
  q2a("2. The failed one's VM?")
  q2b("2. The only control plane's VM?")
  q2c("2. One of several,<br>and none names a leader?")
  q3a("3. A snapshot?")
  q3b("3. A snapshot?")
  replace["Replace a control plane<br>while etcd has quorum"]
  restore["Restore etcd<br>after quorum is lost"]
  with["Recover every control plane<br>with a snapshot"]
  without["Recover every control plane<br>without a snapshot"]
  again["Recreate the cluster"]
  stopped["A control plane's<br>VM is stopped"]
  help["No steps yet:<br>keep everything"]
  dead["Remove a host that<br>is gone for good"]
  q1 -->|yes| q2a
  q1 -->|"no leader,<br>no answer,<br>or none runs"| q2b
  q2a -->|gone| replace
  q2a -->|"shut off"| stopped
  q2a -->|"its host is<br>gone for good"| dead
  q2a -->|"runs, or anything else"| help
  q1 -->|"no leader,<br>no answer,<br>or none runs"| q2c
  q2c -->|"one runs and says<br>no leader, the<br>others are gone"| restore
  q2c -->|"shut off"| stopped
  q2c -->|"its host is<br>gone for good"| dead
  q2c -->|"one runs, and etcd has<br>no data or can't start;<br>the others are gone"| q3a
  q2c -->|"all are gone"| q3b
  q2c -->|"anything else"| help
  q2b -->|"shut off"| stopped
  q2b -->|"its host is<br>gone for good"| dead
  q2b -->|"runs, and etcd has<br>no data or can't start"| q3a
  q2b -->|"runs, and<br>anything else"| help
  q2b -->|gone| q3b
  q3a -->|yes| restore
  q3a -->|no| again
  q3b -->|yes| with
  q3b -->|no| without
```

Every other answer leads to a stop, named under its question.

## 1. Does etcd name a leader?

etcd holds the cluster's state. In the project's root:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
```

- **Expected:** no error.
- **An error that names `secrets.sops.yaml` or your age key:** [the secrets can't be read](#the-secrets-cant-be-read).
- **Any other error** (such as a wrong cluster name or runtime folder): fix what it names and run again.

Ask each control plane that may still run, and end a command that hangs for a minute with Ctrl-C. If none does, go to question 2. `<ip>` is `10.32.<id>.<ip_last_octet>`, from `topology/clusters/<cluster>.yaml`.

```sh
talosctl -n <ip> etcd status
```

- **The same nonzero ID under `LEADER`, from each that names one:** yes. All zeros is no leader, also without an error. If every control plane in that file shows the same nonzero ID, etcd is healthy: see [a cluster's API doesn't answer](api-unreachable.md). Otherwise go to question 2.
- **Different nonzero IDs:** stop writing to the cluster, and ask again after a minute. If they still differ, two clusters may run at once: start and replace nothing, and go to [an old VM came back](control-plane-vm-stopped.md#an-old-vm-came-back).
- **Zeros or `etcdserver: no leader` from each that answers,** still there after a minute: no. Go to question 2.
- **Only timeouts or other errors,** from every one you ask, is no answer, not a no. Check [the API's proxies](api-unreachable.md) first, since `talosctl` goes through them. If they are healthy, go to question 2.

## 2. Is its VM still there?

Ask for each control plane that didn't name a leader. `<vm>` is its name and `<host>` its `host` in the same file. If the host's name doesn't resolve, use the `address` in its own file, `topology/hosts/<host>.yaml`.

```sh
ssh root@<host> virsh domstate <vm>
```

With several, the first line here that fits any of them is yours:

1. **The host doesn't answer:** [the host doesn't answer](#the-host-doesnt-answer).
2. **`shut off`:** [a control plane's VM is stopped](control-plane-vm-stopped.md). Another state that isn't `running`: [there are no steps for it yet](#no-steps-for-your-case-yet).
3. **An error,** but not `failed to get domain`: it doesn't show that the VM is gone, and [there are no steps for it yet](#no-steps-for-your-case-yet).
4. **`running`, or `failed to get domain`,** which means that the VM is gone if both names are right:

| Its VM   | Another one names a leader                                                                                                                                                                | It is the only control plane                                                                                                                                                           | One of several, and none names a leader |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------- |
| **Runs** | [There are no steps for it yet](#no-steps-for-your-case-yet)                                                                                                                              | Question 3 only if [etcd has no data](#etcd-has-no-data) or [can't start](#etcd-cant-start). Anything else, or no answer: [there are no steps for it yet](#no-steps-for-your-case-yet) | [Several are lost](#several-are-lost)   |
| **Gone** | [Replace a control plane while etcd has quorum](../runbooks/control-plane-failure/replace-a-control-plane-while-etcd-has-quorum.md). You lose nothing. About 5 minutes on a small cluster | Question 3                                                                                                                                                                             | [Several are lost](#several-are-lost)   |

### The host doesn't answer

It may be your network. Don't accept a changed SSH host key without knowing why it changed.

- **It is gone for good:** the server is off and never starts again with its disks: it broke or was cancelled. [Remove it](../runbooks/remove-a-host-that-is-gone-for-good.md): you lose its disks, and the page brings back the clusters it has steps for. About 25 minutes for one small cluster.
- **A recovery has begun since it went down, or may have:** keep it off, and don't unlock its disks: there are no steps for this yet. Its VMs start with it: they can bring the old cluster back beside the new one, and writes are lost.
- **Otherwise get it back:** [a host doesn't come back](host-boot-and-unlock.md). Then begin again at question 1.

**Don't** take it out of `hosts` by hand, start another runbook, or wipe a control plane that still runs: leave the host in `hosts` and follow the line above that fits. `cluster sync` fails while a listed host doesn't answer; `autark8s check` still passes, since it only reads files.

### Several are lost

**Don't restart, reset or wipe a control plane that still runs,** nor bootstrap another beside it: leave it running, because it may hold the newest state.

- **One runs and says `no leader`, and the others are gone:** [restore etcd after quorum is lost](../runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md). It saves that state first, then makes the others again. You lose only writes that this one had not received. About 15 minutes on a small cluster.
- **All of them are gone:** go to question 3. If one of them was on a host that is gone for good, [remove that host](../runbooks/remove-a-host-that-is-gone-for-good.md) first.
- **One runs, and its [etcd has no data](#etcd-has-no-data) or [can't start](#etcd-cant-start):** if the others are gone, go to question 3.
- **Anything else,** such as one that runs and gives another answer or none: [there are no steps for it yet](#no-steps-for-your-case-yet). Keep every snapshot, VM and disk that is left.

## 3. Do you have a snapshot?

A file with etcd's whole state. If `topology/clusters/<cluster>.yaml` has `etcd.backups`, the newest is in the bucket it names, under `etcd/`: download it with your provider's console or client, and keep its name. Its name is `<cluster>-<time>.snap.zst.age`, or what its owner called it.

Look also where you or another admin keep them, in the project's root, and in the folder that `autark8s cluster runtime-folder <cluster>` prints. Then check it, from the project's root. This works while the cluster is down:

```sh
autark8s cluster snapshot verify <cluster> <file>
```

- Expected: it is whole, and a Secret in it opens with the cluster's key. You have a snapshot.
- **On an error,** keep the file as it is. What the error says decides:
  - **The snapshot is `not whole`, or the cluster's key `opens none of its Secrets`:** it is no use here. Look for another one. Only when every file you found ended like this, go on as if there were none anywhere.
  - **`none of your age keys opens` it:** it may be a good one. Ask another admin to run this.
  - **Nothing shows whose it is, it is a copy of etcd's own database file, or the command crashes (`panic`):** [there are no steps yet](#no-steps-for-your-case-yet).
  - **Anything else** says nothing about the snapshot, such as a full disk. Fix what it names, and run this again.

A move's `etcd-before-move.snapshot` isn't tested, also when it passes: if it is all you have, keep it, and [there are no steps for it yet](#no-steps-for-your-case-yet).

| Control planes   | A snapshot: you lose what changed after it                                                                                                                             | None anywhere                                                                                                                                                                                                                                                             |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **One runs**     | [Restore etcd after quorum is lost](../runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md). About 5 minutes on a small cluster, 15 if others are lost | [Recreate the cluster](../runbooks/control-plane-failure/recreate-a-cluster.md), which saves etcd's file first. You lose what only etcd held: Secrets made in the cluster, and each volume's link to its data. About 15 minutes on a small cluster                        |
| **None is left** | [Recover every control plane with a snapshot](../runbooks/control-plane-failure/recover-every-control-plane-with-a-snapshot.md). About 10 minutes on a small cluster   | [Recover every control plane without a snapshot](../runbooks/control-plane-failure/recover-every-control-plane-without-a-snapshot.md). You lose what only etcd held: Secrets made in the cluster, and each volume's link to its data. About 15 minutes on a small cluster |

### etcd has no data

```sh
talosctl -n <ip> service etcd
```

```sh
talosctl -n <ip> get etcdmembershipstatus
```

- **Talos 1.15:** `service "etcd" is not registered on any nodes` from the first and `PHASE` `joining` from the second. The first alone can be a node that still boots. An `ERROR` `error getting etcd member list` beside it is expected. `PHASE` `preparing` is not this: ask again after a minute.
- **Talos 1.14:** `STATE` `Preparing` from the first and an error from the second, which it doesn't know.

### etcd can't start

```sh
talosctl -n <ip> service etcd
```

`STATE` is `Failed`, or `Waiting` with `going to restart forever` beside it, and still is after a minute. Then read why:

```sh
talosctl -n <ip> logs etcd
```

- **A cause outside its data,** such as a full disk or a network it can't reach: fix that instead.
- **A cause in its data,** such as a crash whose lines name `etcd/server/v3/storage`: go on where you came from.
- **You can't tell:** [there are no steps for it yet](#no-steps-for-your-case-yet).

## The secrets can't be read

Every recovery needs `talos/<cluster>/secrets.sops.yaml` and an age key that decrypts it.

- **The file is missing:** take it from the project's git history.
- **Your key doesn't decrypt it:** ask another admin to run the recovery.
- **No copy of the file, or no admin's key, is left:** look in every clone of the project and every backup of a `keys.txt` first. Without them this cluster can't be recovered, even from a snapshot. [Create a new cluster](../runbooks/create-a-cluster.md) or re-provision this cluster.

## No steps for your case yet

Nobody has run a recovery for this case yet, so there are no steps we can vouch for. **Keep every VM, disk and snapshot,** leave running what runs, and start nothing that is off. Stay logged in: a logout can delete a snapshot in the runtime folder.

When you have answered all the questions, you are welcome to tell us about your case in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), with your answers and the exact errors. Discussions are public: never post a snapshot, a secrets file, a kubeconfig, a talosconfig or any other secret there.

## Healthy

```sh
talosctl -n <ip> etcd members
```

```sh
talosctl -n <ip> service etcd
```

Every control plane is a member with `LEARNER` `false`, and `service etcd` says `Running` with `HEALTH` `OK`.
