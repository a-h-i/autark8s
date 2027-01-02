# A snapshot before Kubernetes

Working steps for [#2249](https://github.com/a-h-i/autark8s/issues/2249).

1. Share the voter check and the reason to stop in `clustersync`. Test both commands with and without a majority, including a list that could not be read.
2. In both plans put a snapshot before Kubernetes. Check the current folder and the project admins' recipients before asking. Exercise decline, success and failure through both commands. Check the trace excludes tool output and private paths.
3. Prove on three control planes that a failed snapshot holds Kubernetes and Machines while Files can run. Retry and verify the saved snapshot. Describe both commands in the Kubernetes upgrade procedure and design, the plan in the cluster plans page, and the change in the release notes.

The CLI trusts the same admin keys as `cluster snapshot take`. Only `etcdtake.Take` chooses the source and handles the plain snapshot. A retry takes a new one.
