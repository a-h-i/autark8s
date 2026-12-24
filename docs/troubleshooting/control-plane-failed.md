# A control plane has failed

For a cluster whose API doesn't answer, or with a control plane that is down. Three questions at most lead to your page. Pods on other nodes keep running meanwhile, so you have time to answer them.

**Until you are on that page,** don't reset, wipe, reboot or bootstrap a control plane, even where a node's log asks for `talosctl bootstrap`. Answer no when `autark8s cluster sync` asks, and stay logged in: logging out deletes a snapshot in the runtime folder.

```mermaid
flowchart TB
  q1("1. Does etcd name a leader?")
  q2a("2. The failed one's VM?")
  q2b("2. The only control plane's VM?")
  q3a("3. A snapshot?")
  q3b("3. A snapshot?")
  replace["Replace a control plane<br>while etcd has quorum"]
  restore["Restore etcd<br>after quorum is lost"]
  with["Recover every control plane<br>with a snapshot"]
  without["Recover every control plane<br>without a snapshot"]
  help["Ask for help"]
  q1 -->|yes| q2a
  q1 -->|"no leader,<br>no answer,<br>or none runs"| q2b
  q2a -->|gone| replace
  q2b -->|"runs, and etcd is<br>Preparing or Failed"| q3a
  q2b -->|"runs, and<br>anything else"| help
  q2b -->|gone| q3b
  q3a -->|yes| restore
  q3b -->|yes| with
  q3b -->|no| without
```

Every other answer leads to a stop, named under its question.

## 1. Does etcd name a leader?

etcd holds the cluster's state. In the project's root:

```sh
export TALOSCONFIG=/dev/null
config="$(autark8s cluster talosconfig <cluster>)" &&
  export TALOSCONFIG="$config"
```

- **An error:** [the secrets can't be read](#the-secrets-cant-be-read).

Ask each control plane that may still run. If none does, go to question 2. `<ip>` is `10.32.<id>.<ip_last_octet>`, from `topology/clusters/<cluster>.yaml`.

```sh
talosctl -n <ip> etcd status
```

- **An ID under `LEADER`, from any of them:** yes. The cluster's state is safe. If all of them show it, etcd is healthy: see [a cluster's API doesn't answer](api-unreachable.md). Otherwise go to question 2.
- **`etcdserver: no leader`,** still there after a minute: no. Go to question 2.
- **A timeout or another error** is no answer, not a no. Check [the API's proxies](api-unreachable.md) first, since `talosctl` goes through them. If they are healthy, go to question 2.

## 2. Is its VM still there?

Ask for each control plane that didn't name a leader. `<vm>` is its name and `<host>` its `host` in the same file.

```sh
ssh root@<host> virsh domstate <vm>
```

With several, the first line here that fits any of them is yours:

1. **The host doesn't answer:** [the host doesn't answer](#the-host-doesnt-answer).
2. **`shut off`,** or another state that isn't `running`: [the VM is stopped](#the-vm-is-stopped).
3. **An error,** but not that there is no such domain: it doesn't show that the VM is gone. [Ask for help](#ask-for-help).
4. **`running`, or no such domain,** which means that the VM is gone if both names are right:

| Its VM   | Another one names a leader                                                                                                      | It is the only control plane                                                                                                                | One of several, and none names a leader |
| -------- | ------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------- |
| **Runs** | No page covers it: [ask for help](#ask-for-help)                                                                                | Question 3 only if `talosctl -n <ip> service etcd` says `Preparing` or `Failed`. Anything else, or no answer: [ask for help](#ask-for-help) | [Several are lost](#several-are-lost)   |
| **Gone** | [Replace a control plane while etcd has quorum](../runbooks/replace-a-control-plane-while-etcd-has-quorum.md). You lose nothing | Question 3                                                                                                                                  | [Several are lost](#several-are-lost)   |

## 3. Do you have a snapshot?

It is a file with etcd's whole state. Nothing takes one for you, so it exists only if someone did. On macOS, first run `export XDG_RUNTIME_DIR="${TALOSCONFIG%/autark8s/*}"`.

```sh
ls -l "$XDG_RUNTIME_DIR/autark8s/<cluster>/"
```

Look for `etcd.snapshot`, then where you or another admin keep copies. A move's `etcd-before-move.snapshot` isn't tested: if it is all you have, [ask for help](#ask-for-help).

| Its VM   | A snapshot: you lose what changed after it                                                                                                     | None anywhere                                                                                                                                                                                                                                       |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Runs** | [Restore etcd after quorum is lost](../runbooks/restore-etcd-after-quorum-is-lost.md). About 5 minutes on a small cluster                      | Don't wipe it: its disk may hold the only copy of the state. [Ask for help](#ask-for-help)                                                                                                                                                          |
| **Gone** | [Recover every control plane with a snapshot](../runbooks/recover-every-control-plane-with-a-snapshot.md). About 10 minutes on a small cluster | [Recover every control plane without a snapshot](../runbooks/recover-every-control-plane-without-a-snapshot.md). You lose what only etcd held: Secrets made in the cluster, and each volume's link to its data. About 15 minutes on a small cluster |

## Where there are no steps yet

### The host doesn't answer

Not tested. It may be your network. Don't accept a changed SSH host key without knowing why it changed.

- **Keep it off if a recovery has begun since it went down, or may have,** and [ask for help](#ask-for-help). Its VMs start with it: they can bring the old cluster back beside the new one, and writes are lost.
- **Only when you know that none has,** get it back: [a host doesn't come back](host-boot-and-unlock.md). Then begin again at question 1.
- **Don't** take it out of `hosts`, start a runbook, or wipe a control plane that still runs. `cluster sync` fails while a listed host doesn't answer.

If it is gone for good, [ask for help](#ask-for-help).

### The VM is stopped

Not tested. Its disk may still hold etcd's whole state.

- **Keep the VM and its disk.** Don't restore a snapshot, remove its etcd member or make the VM again.
- **Don't start it** if a move reset it, or if a recovery has begun since it stopped, or may have: the old cluster can come back beside the new one, as above.
- **Find out why it stopped:** on its host, the end of `/var/log/libvirt/qemu/<vm>.log` gives a reason.

Then [ask for help](#ask-for-help) before you start it.

### Several are lost

Not tested: no runbook here covers it.

- **One still runs:** don't restart, reset or wipe it, and don't bootstrap another beside it. It may hold the newest state.
- **All are gone:** keep every snapshot you have.

Then [ask for help](#ask-for-help).

### The secrets can't be read

Every recovery needs `talos/<cluster>/secrets.sops.yaml` and an age key that decrypts it.

- **The file is missing:** take it from the project's git history.
- **Your key doesn't decrypt it:** ask another admin to run the recovery.
- **The file or every key is lost for good:** the cluster can't be recovered, even from a snapshot. You can [create a new one](../runbooks/create-a-cluster.md) from the project.

## Ask for help

Ask in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), with your answers to the questions and the exact errors. Discussions are public: never attach a snapshot, a secrets file, a kubeconfig or a talosconfig.

## Healthy

```sh
talosctl -n <ip> etcd members
talosctl -n <ip> service etcd
```

Every control plane is a member with `LEARNER` `false`, and `service etcd` says `Running` with `HEALTH` `OK`.
