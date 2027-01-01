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

## Downloads

Each download ends by a limit, in a message that says what did not arrive. The limits are constants.

| Download                             | Tried again by                                      | Ends                                                               |
| ------------------------------------ | --------------------------------------------------- | ------------------------------------------------------------------ |
| A release tag's commit, GitHub's API | Us, in `release/github.go`: 3 attempts              | After 10 s an attempt, 45 s in all                                 |
| The release's signature              | `cosign`: 3 attempts a request                      | After 1 minute, its `--timeout`; the CLI stops it 5 s later        |
| The release's files                  | `flux`: 3 attempts a request                        | After 2 minutes, its `--timeout`                                   |
| Kubernetes and CRD schemas           | `kubeconform`: 3 attempts a schema                  | After 60 s in which nothing arrived                                |
| OpenTofu modules, on every run       | Us, in `tofu-validate.sh`: 3 attempts of `tofu get` | The same                                                           |
| OpenTofu providers                   | `tofu`: 2 attempts at the registry, 3 at an archive | The same; a silent registry after about 10 s an attempt, by `tofu` |

- **We retry only where the tool does not.** Three attempts of ours around three of a tool's would make nine. Modules are fetched by `tofu get`, before `tofu init`, so that our retry does not repeat the providers' own.
- **Our retry is for a server that gave no answer:** a timeout, a failed connection, a 5xx or a 429. It waits 1 s, then 2 s, each with up to half as much again at random. For GitHub's API it waits for as long as GitHub asks; a wait that does not fit in the 45 s ends it at once, with the time to try again.
- **60 s without a byte, and not a limit on the whole download.** `_watched` in `lib.sh` watches the folder the tool writes to. Rejected: 10 minutes for the whole, which would cut off a slow line that still moves and leave a dead one waiting for 10 minutes. `kubeconform` stores a schema once it is whole, and the largest is 0.9 MB, so a line of 15 KB/s is enough.
- **A run that waits for another run's provider download gets no bytes either,** because OpenTofu locks its cache. So the message says "nothing arrived", and not that the server is down.
- **`cosign` has a limit of its own for Sigstore,** which its `--timeout` does not cover: with that server silent, 3.1.7 ended after 61 s with the flag at 5 s, 60 s and 200 s alike. Requests add up, so the CLI stops it. The minute is ample: a verification fetched 63 KB in 3 s.
- **A check that gave up on a download starts no further one.** Else 32 runs of `kubeconform` could each wait 60 s. It costs that a fault which only a later download would show is found on the next run. What was found before stays a `FAIL`.
- **Clusters share the failure to reach a release, never a release that was fetched,** and only when all that decides the download and its verification is the same: the address, the tag, the digest, `insecure` and `verify`.
- **In doubt it is a `FAIL`,** in the tool's words. `kubeconform` says "giving up after" for a server that gave no answer, and not for a kind without a schema. Each error that `tofu` prints must be such a server.
- **Only `cosign` and `flux` are killed when they ignore a SIGTERM,** after 5 s. Rejected: the same for every tool whose output the CLI reads, because a killed `helm` can leave an upgrade half recorded.

## Running and printing

- **As many checks and builds at once as the machine has threads, and at least 4.** Only three checks download by themselves, so one place is always free for the others. A check takes its place once its input is ready, so waiting for the release costs none.
- **Rejected: `errgroup`.** A check that waits for a download would hold a place.
- **Rejected: groups of checks that may not run together.** No two of the checks were found that can't. The first such pair would bring them back.
- **What a check started ends with it.** The runner kills the check's process group, because a tool that is stopped can leave a child behind, as `tofu` leaves its `git`.
- **Each result is printed as it ends, and the findings follow in name order.** A reason that held up several checks is printed once, with their names.
- **After 10 s in which nothing was printed, the checks still running are named on stderr.** That covers every wait, also a retry inside a tool, which we can't see.
- **After Ctrl-C the findings of the checks that ended are printed.** One that was interrupted has no result.
