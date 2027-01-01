# Decisions

## Checks and commands

### An outside tool's answer is a method of the facade

- **Decided (the maintainer, 2026-12-31):** when a command first needs one, it is a method of the facade, with its code in a package below. None is built now.

## Downloads

### A download has a time limit, retries a little and ends in a clear error

- **Decided (the maintainer, 2026-12-31):** and the help and the docs say what needs the network.
- **Rejected:** a retry of ours around `cosign`, `flux`, `kubeconform` or `tofu`. Each has its own already, so three of ours would make nine attempts. OpenTofu's modules are the exception: it makes one attempt.

### The limits are constants

- **Decided (the maintainer, 2027-01-01):** 10 s an attempt, 3 attempts and 45 s in all for GitHub, 1 minute for the signature, 2 minutes for the release's files. What each rests on is in [findings.md](findings.md#downloads); the minute for the signature is a guess.

### The CLI itself ends a `cosign` that goes on

- **Decided (2027-01-01, under the maintainer's go-ahead for the plan):** 5 s after `--timeout 1m`, as an outage.
- **Why:** with Sigstore silent, `cosign` 3.1.7 ended after 61 s with `--timeout` at 5 s, 60 s and 200 s alike: it has a limit of its own there, for each request. The minute is ample: a verification fetched 63 KB in 3 s.

### A check that gave up on a download starts no further one

- **Decided (2027-01-01, as above):** and clusters share only the failure to reach a release, by all that decides its download and its verification.
- **Why:** the limits add up. With three clusters and a silent server, `kustomize` could wait 60 s for each of up to 32 runs of `kubeconform`, and `tofu-validate` 9 minutes.
- **Costs:** a fault that only a later download would have shown is found on the next run.

### Only `cosign` and `flux` are killed

- **Decided (2027-01-01, as above):** 5 s after SIGTERM.
- **Rejected:** the same for every tool whose output the CLI reads. A killed `helm` can leave an upgrade half recorded.

### Schemas, modules and providers are stopped after 60 s in which nothing arrives

- **Decided (the maintainer, 2027-01-01):** a function watches the folder the tool writes to.
- **Rejected:** a plain limit of 10 minutes on the whole download, which needs no watcher. It would cut off a slow line that still moves, and leave a dead one waiting for 10 minutes.
