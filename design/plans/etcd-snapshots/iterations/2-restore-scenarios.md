Status: approved 2026-12-31

# 2 · Restore a local file: scenarios

Outer interface: `autark8s cluster snapshot restore <cluster> <file> [--node <name>] [--gone <name>]...`. It asks before it changes anything; elsewhere than in a terminal it changes nothing without `--apply`.

## A restore

1. **Nothing is left behind.** Given a cluster that wrote thousands of revisions after its snapshot, and a control plane whose etcd waits, when I run `restore` and say yes, then etcd runs with the snapshot's state and I am told so. With nothing restarted by hand, a new pod starts on the worker, and Flux and cert-manager work.
2. **Again, from the same file.** Given that restored cluster, which wrote on and then lost its etcd again, when I restore the same file, then the outcome is that of 1. The file itself is unchanged.
3. **Several control planes.** Given three that all wait, when I run `restore`, then it takes the first by name and says so, and the other two join it.

## Refused, with nothing changed

4. **A file that `verify` refuses:** damaged, another cluster's, not to be told, missing or an empty path. No node is asked.
5. **An etcd with data.** Given any control plane whose etcd runs, has no leader or keeps crashing, when I run `restore`, then it refuses and names it, also when I pass it with `--gone`.
6. **A control plane that doesn't answer.** Then it refuses and names it. When I pass it with `--gone`, it goes on, and the question says that a restore beside one that still runs makes a second cluster.
7. **Not ready yet.** Given a node that still installs or starts, then it says to wait. On Talos 1.14 it says that the steps by hand apply, and which page has them.
8. **It changed while I read the question.** Given a control plane that starts to run etcd before I answer yes, then it refuses.
9. **A clock that is wrong.** Given a node whose time is not after the snapshot's, then it refuses and says why.

## How it ends

10. **etcd refused the file.** Then it fails, shows etcd's reason, and says that the node waits again. A good file restored after it is reported as a success, not with the old reason.
11. **Nobody knows.** Given a connection that is lost after the file was sent, or an etcd that doesn't start in time, then it fails, says that the outcome is unknown and not to restore or wipe again, and gives the commands that only look.
12. **I say no, or interrupt it** before the file is sent. Then nothing changed, and no copy of the snapshot is left.

## The pages

13. **The three recovery pages use it** in place of `talosctl bootstrap --recover-from`, and keep the steps by hand for Talos 1.14. The restarts of the kubelet and Cilium stay until the maintainer has seen the runs below.

## Shown live, not by a test

- 1 and 2 on the dev platform with one control plane, and 3 with three.
- The live tests `survivor`, `lost --three` and `lost --three --one-left broken` on the new command, with neither restart.
- 10 with a file that is damaged after our own check, so that Talos refuses it.

## Read one by one

5, 6, 8 and 11: a mistake there makes a second cluster or wipes the last copy.

## Not covered

- Wiping etcd or making VMs: the runbooks keep those steps.
- More than 1,000 revisions a second on average.
