# Plans that change a cluster

How `autark8s cluster upgrade` is built: a plan of steps, and the code that makes each change. What the upgrade does, and why, is in [kubernetes-upgrades.md](kubernetes-upgrades.md).

| Package                    | Holds                                                       |
| -------------------------- | ----------------------------------------------------------- |
| `cli/internal/syncplan`    | The step, the plan, and what runs it. It knows no cluster   |
| `cli/internal/clustersync` | How each change to a cluster is made, and a command's plan  |
| `cli/autark8s/cmd/cluster` | The flags, the run's private folder, the question, the exit |

`cluster sync` has no plan of steps. It calls the same `Kubernetes` of `clustersync` where it upgrades, with its own question and its own words on carrying on.

## A step

A step has an ID, one command, and what comes before and after it:

| Part      | When                            | For Kubernetes                                                                                                        |
| --------- | ------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `Preview` | before the question             | `talosctl`'s dry run, then [the check](kubernetes-upgrades.md#the-check-of-etcd-and-the-nodes)                        |
| `Run`     | after the yes                   | `talosctl upgrade-k8s`; where it stops, what this run finished, the check, and how to carry on                        |
| `Verify`  | after a command that ended well | [the check once more](kubernetes-upgrades.md#after-a-successful-upgrade), which fails on a kubelet on another version |

- **A preview that fails ends the command before the question.**
- **A preview changes no version, and is not read-only:** `talosctl`'s dry run pulls the images and applies each control plane's machine config again.
- **Only a command that ended well can make a step done.** An upgrade that stopped at the manifests shows every kubelet on the new version, so a check alone can't tell. `Verify` can still fail the step, and is not asked after a failure.
- **The plan alone decides what runs next and how a step ended.** A step starts once the one before it is done. The command reads the results, and prints and exits by them.
- **A plan is made in one place and can't be changed afterwards.** What was previewed is what runs.
- **Ctrl-C reads nothing more from the cluster.** Every read is under the run's context, so the list of what is done comes from what `talosctl` had shown.

## The plan of `cluster upgrade`

- **It always has the Kubernetes step, and asks nothing about an upgrade being due.** After a stop, every machine config can name the file's version while a kubelet or the manifests are behind, and this command is then the way on.
- **The command holds the private folder,** with the admin certificate of 12 hours, and removes it however the run ends.
- **The step prints as it goes,** since an upgrade takes long and the operator follows it. What it prints to standard output and to standard error is given to it.
