# The checks of a project

How `autark8s check` runs its checks, and why. [A check's own rules](../docs/contributing/test-writing-guide.md#8-writing-a-check) are for whoever writes one.

The runner, `cli/internal/check`, prepares what the chosen checks read, runs them, and hands over each result as it ends. The command, `cli/autark8s/cmd/check.go`, is the only one that prints.

## Inputs

- **Two inputs are prepared once for all checks, and only when a chosen check reads them:** each cluster's tree, which needs the platform's release, and what kustomize builds of it. The other checks start at once, so they finish during an outage and need no network for it.
- **Which of our checks read them** the runner sees in the check's file: it names `cluster_tree` or `cluster_build`. One that it did not recognise is `NOT RUN` when it calls such a function.
- **An adopter's check, given with `--checks`, always waits for both.** It can read them through a file it sources, or directly, and no reading of its text finds every way.

## Results

- **`PASS` means that the check looked at everything it should.** One that passed without one of its inputs is `NOT RUN`, and the command fails as it does for a `FAIL`. A `FAIL` stays a `FAIL`.
- **The functions of `lib/lib.sh` record each tree and build they could not give,** so a check that drops the error does not pass, and one that never asked for the missing folder does. For an adopter's check, everything that is missing counts.
- **A fault in the project is a `FAIL` of `kustomize`:** a folder that does not build, a release that can't be verified. An outage is no fault, so `kustomize` is then `NOT RUN` too.
- **In doubt it is a `FAIL`.** `outage` in `cli/internal/platform/platform.go` knows an outage by the final error that `cosign` and `flux` print: a failed connection, a 5xx or a 429. Both exit 1 for an outage and for other errors. It reads what came of the first request that the error names, and nothing after it, because a registry chooses that text.
- **"No valid signature" is said only for `cosign`'s exit codes 10, 12 and 13.** `cosign` 3.1.7 exits 1 when a release is signed by another identity (run on the release v0.2.6 with a wrong one), so that message is "could not be verified", with what `cosign` said.

## Running and printing

- **As many checks and builds at once as the machine has threads, and at least 4.** Only three checks download by themselves, so one place is always free for the others. A check takes its place once its input is ready, so waiting for the release costs none.
- **Rejected: `errgroup`.** A check that waits for a download would hold a place.
- **Rejected: groups of checks that may not run together.** No two of the checks were found that can't. The first such pair would bring them back.
- **Each result is printed as it ends, and the findings follow in name order.** A reason that held up several checks is printed once, with their names.
- **After 10 s in which nothing was printed, the checks still running are named on stderr.** That covers every wait, also a retry inside a tool, which we can't see.
- **After Ctrl-C the findings of the checks that ended are printed.** One that was interrupted has no result.
