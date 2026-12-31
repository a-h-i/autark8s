Status: approved 2026-12-31

# In CI · Snapshots and a restore on Talos in containers: scenarios

The maintainer asked for this on 2026-12-31. A script test, `mise-tasks/tests/manage-clusters/snapshot-containers`, beside `upgrade-containers` and with its helpers: Talos in rootless podman, the hosts' API proxy, an S3 server and the built CLI. `kind` has no Talos API, so our commands can't run against it.

1. **Our own snapshot.** Given a running cluster, when I run `take`, then `verify` accepts the file.
2. **One of talos-backup's.** Given the released `talos-backup` image, with only the role `os:etcd:backup`, when it uploads to the S3 server, then `verify` accepts the object as it is, and `decrypt` opens it. Once with a post-quantum key and once with a classic one.
3. **A restore from it.** Given objects made and thousands of writes after that snapshot, when the control plane is lost and made again, and I run `restore` on the object of `talos-backup`, then the API is back, a Secret from before has its value, an object from after is gone, and a new pod starts on the worker, which ran through all of it.
4. **A refusal by a real node.** Given that restored cluster, when I run `restore` again, then it is refused, since etcd has data.
5. **It runs only when it matters.** Given a pass, when nothing it reads changed, then the pass is replayed. It runs again after a change to the snapshot commands and what they use, to the pinned versions of Talos, Kubernetes or `talos-backup`, to the proxy's template, or to the test itself.

## When it lands

- **With 1 and 2, right after iteration 1,** in a pull request of its own. `talos-backup` runs beside the cluster there, so this does not wait for the schedule.
- **3 and 4 with iteration 2,** which brings `restore`.
- **Iteration 3** makes the test take the version of `talos-backup` from the manifest it adds.

It runs in CI, and the pre-push hook leaves it out, as it does `upgrade-containers`.

## What it can't show

Cilium, Flux and cert-manager after a restore, the job inside the cluster with its network policy, and a real loss of a VM. [The live test across iterations 1 to 3](across-1-to-3-scenarios.md) shows those.
