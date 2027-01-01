# Design

Status: approved 2027-01-01

Why it is so, and what was rejected, is in [decisions.md](decisions.md).

## Goals

- `PASS` means that the check looked at everything it should.
- A slow or dead network holds up only the checks that need it, and ends in a message that says what to do.

## The parts

| Part                                                 | Does                                                                                                   |
| ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| The runner, `cli/internal/check`                     | Prepares what the chosen checks read, runs them within a limit, and hands each result to one collector |
| The collector, in `cli/autark8s/cmd/check.go`        | Is the only one that prints                                                                            |
| The downloads, in `release`, `platform` and `lib.sh` | Each have a time limit and one owner of the retry                                                      |

## The runner

Built: [project-checks.md](../../project-checks.md) says how it works.

## The downloads

Four of the six already retry, so we add a retry only to the two that do not. What each number rests on is in [findings.md](findings.md#downloads).

| Download                             | Retry belongs to                                    | Time limit today            | New time limit                              |
| ------------------------------------ | --------------------------------------------------- | --------------------------- | ------------------------------------------- |
| A release tag's commit, GitHub's API | **Us:** there is none today                         | None                        | 10 s an attempt, 3 attempts, 45 s in all    |
| The release's signature              | `cosign`: 3 attempts a request                      | 3 min, its default          | `--timeout 1m`                              |
| The release's files                  | `flux`: 3 attempts a request                        | 5 min, its default          | `--timeout 2m`                              |
| Kubernetes and CRD schemas           | `kubeconform`: 3 attempts a schema                  | None                        | Stopped after 60 s in which nothing arrived |
| OpenTofu modules, on every run       | **Us:** there is none today                         | None                        | The same 60 s, 3 attempts                   |
| OpenTofu providers                   | `tofu`: 2 attempts at the registry, 3 at an archive | Registry 10 s, archive none | The same 60 s                               |

- **Our retry** is for a timeout, a connection error, a 5xx and a 429, never for a 404 or any other answer. It waits 1 s, then 2 s, each with up to half as much again at random. For GitHub it waits what `Retry-After` says, and one that does not fit in the 45 s ends it at once, with the time to try again. Ctrl-C ends a wait at once. The error says how many attempts were made.
- **Modules are fetched by `tofu get`, before `tofu init`.** It fetches nothing else, so our retry never repeats the providers' own.
- **60 s without a byte, not a limit on the whole download:** a provider archive on a slow line goes on as long as it moves. One function in `lib.sh` watches the folder the tool writes to, which is its own, and serves `kubeconform` and `tofu`.
- **Never retried:** a bad signature or checksum.
- **The CLI stops a `cosign` that still runs 5 s after its `--timeout`,** as an outage: the flag does not cover Sigstore.
- **A check that gave up on a download starts no further one.** What it found before stays a `FAIL`. Two clusters share a release that could not be fetched, never one that was, and only when the address, the tag, the digest, `insecure` and `verify` are the same.
- **`cosign` and `flux` are killed 5 s after a SIGTERM that they ignore.** `helm`, `kubectl` and `sops`, which the same code runs, are not.
- **The help and the docs say** which hosts a run needs, what is cached, that modules are not, and which checks need no network. [git-hooks-and-ci.md](../../../docs/project/git-hooks-and-ci.md) has most of it, without the modules.

## Iterations

Each is one pull request, and 3 builds on 2.

1. **Topology rules through the facade.** Built, as [topology.md](../../../docs/project/topology.md#rules-on-where-the-vms-are) says.
2. **The runner.** Built, as [project-checks.md](../../project-checks.md) says.
3. **The downloads.**
   - **Outcome:** no download waits for ever, and each ends in a message that says what to do.
   - **Holds:** the table above, the watch on silence, `NOT RUN` for schemas, modules and providers, the help and the docs.
   - **Shown by:** local servers that are silent, that answer 503, 404 and 429, and one that sends an archive slowly but steadily, which must finish. Then one real run with empty caches, and one offline.
   - **Watch:**
     - `kubeconform` reports a download that failed as `statusError`, as it does a kind without a schema. Only the first is `NOT RUN`.
     - A missing lock file also fails `tofu init` ([#1043](https://github.com/a-h-i/autark8s/issues/1043)), and stays a `FAIL`.
     - A run that waits for another run's provider download gets no bytes either. After 60 s it is `NOT RUN`, so the message says "nothing arrived", and not that the server is down.
     - GitHub's `get` also serves `update` and `repo host-keys`, which gain the retry.

## Calls made without the maintainer

1. Three more faults stay with OpenTofu: a cluster on a vSwitch without a `vlan`, more than 32 MACs on a vSwitch port, and more than nine hosts. Each would be one more rule of the same kind, added when someone meets it.
2. Schemas, modules and providers are still fetched inside their checks. Which schemas are needed is known only once the manifests are built.
3. The download of a new CLI by `autark8s update` has no time limit either. It is not a check, so it is left out here.
4. Iterations 2 and 3 get their scenarios when each is next to be built.

## Left to the builder

How a script says `NOT RUN` for its own downloads, and the names in the code.
