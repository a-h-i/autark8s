# Design

Status: draft

What is marked **proposed** waits for a yes in [questions.md](questions.md). The rest is [decided](decisions.md).

## Goals

- A topology that OpenTofu would refuse is refused by `autark8s check`, and by a command that uses it.
- `PASS` means that the check looked.
- A slow or dead network holds up only the checks that need it, and ends in a message that says what to do.

## The parts

| Part                                                 | Does                                                                                                   |
| ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `cli/internal/topology`                              | Holds the rules. The facade, `cli/internal/model`, runs them in the validation it has                  |
| The runner, `cli/internal/check`                     | Prepares what the chosen checks read, runs them within a limit, and hands each result to one collector |
| The collector, in `cli/autark8s/cmd/check.go`        | Is the only one that prints                                                                            |
| The downloads, in `release`, `platform` and `lib.sh` | Each have a time limit and one owner of the retry                                                      |

A command asks the facade. It never names a check or calls the runner.

## The runner

- **Limit:** as many checks and builds at once as the machine has threads, and at least 4. Only three checks download by themselves, so one place is always free for the others.
- **`semaphore.Weighted` from `golang.org/x/sync`, not `errgroup`** (proposed): a check takes its place after its input is ready, so waiting for a download costs no place, and Ctrl-C ends the wait for a place.
- **Inputs are prepared once, and only when a chosen check reads them** (proposed). There are two: a cluster's tree, which needs the platform's release, and what kustomize builds of it. Eight checks read them. The others start at once.
- **Three results** (proposed): `PASS`, `FAIL` and `NOT RUN`, the last with its reason. `NOT RUN` makes the command fail, as `FAIL` does.
  - **A fault in the project stays a `FAIL`,** from the `kustomize` check as today: a folder that does not build, a release with a bad signature. The other checks that read that input are `NOT RUN`, and name it.
  - **What could not be fetched is `NOT RUN`** for every check that needs it.
  - **In doubt it is a `FAIL`.** When one check finds a fault and also misses an input, `FAIL` wins.
- **What is printed** (proposed): a line for each check as it ends, then the findings in name order, then the summary. After Ctrl-C the lines already printed stay, and the findings of the checks that ended follow.

```text
PASS topology-schema
FAIL host-capacity
NOT RUN kustomize
host-capacity:
  ...
kustomize:
  not run: the platform's release for ci could not be fetched: ghcr.io did not answer within 2 minutes. Check the network, then run again.
autark8s: 1 of 25 checks failed: host-capacity; 1 not run: kustomize
```

## The downloads

The tools already retry, so we add a retry only where there is none: our own request to GitHub. The numbers are **proposed**; what each rests on is in [findings.md](findings.md#downloads).

| Download                             | Retry belongs to                                    | Time limit today          | Proposed                                    |
| ------------------------------------ | --------------------------------------------------- | ------------------------- | ------------------------------------------- |
| A release tag's commit, GitHub's API | **Us:** there is none today                         | None                      | 10 s an attempt, 3 attempts, 45 s in all    |
| The release's signature              | `cosign`: 3 attempts a request                      | 3 min, its default        | `--timeout 1m`                              |
| The release's files                  | `flux`: 3 attempts a request                        | 5 min, its default        | `--timeout 2m`                              |
| Kubernetes and CRD schemas           | `kubeconform`: 3 attempts a schema                  | None                      | Stopped after 60 s in which nothing arrived |
| OpenTofu providers                   | `tofu`: 2 attempts at the registry, 3 at an archive | 10 s registry, no archive | The same 60 s                               |

- **Our retry** is for a timeout, a connection error, a 5xx and a 429. It is never for a 404 or any other answer. It waits 1 s, then 2 s, each with up to half as much again at random, or what `Retry-After` says. A `Retry-After` that does not fit in the 45 s ends it at once, with the time to try again. Each retry prints one line. Ctrl-C ends a wait at once.
- **60 s without a byte, not a limit on the whole download:** a provider archive on a slow line goes on as long as it moves. One function in `lib.sh` watches the folder the tool writes to, and serves both tools.
- **A quiet tool gets a line too.** We can't see a tool's own retries, so when nothing was printed for 10 s the collector names the checks still running, on stderr.
- **Never retried:** a bad signature or checksum.
- **The help and the docs say** which hosts a first run needs, that later runs use the caches, and which checks need no network. [git-hooks-and-ci.md](../../../docs/project/git-hooks-and-ci.md) has most of it already.

## Iterations

Each is one pull request. 2 and 3 can be built without 1.

1. **Topology rules through the facade.**
   - **Outcome:** `check`, `cluster sync` and the host playbook commands refuse what only a plan refuses today, before any prompt or change.
   - **Holds:** five rules:
     - a cluster's exclusive vCPUs outnumber a host's exclusive cores;
     - a core is exclusive and shared on one host;
     - a VM's disk is in a pool its host does not have;
     - a cluster's VMs are on two hosts, and it is on no vSwitch;
     - two hosts have one `libvirt_uri` (proposed).
   - **Also proposed:** two clusters may not both have exclusive VMs on one host, since OpenTofu gives both the same cores.
   - **Pages corrected:** [topology.md](../../../docs/project/topology.md) ("Rules the module checks" and "Rules the checks enforce"), [hosts.md](../../hosts.md) (the row on cores) and [add-a-host-to-a-cluster.md](../../../docs/runbooks/add-a-host-to-a-cluster.md). OpenTofu keeps its own rules as the last guard.
   - **Shown by:** [its scenarios](iterations/1-topology-rules-scenarios.md).
   - **Watch:**
     - It starts from [#2254](https://github.com/a-h-i/autark8s/pull/2254), and refuses or warns as that does: a fault that touches a host the command acts on is refused, one elsewhere is the warning line.
     - The vSwitch rule counts the hosts that have VMs, not those listed: a move lists two for a while.
     - `host pull` repairs a host file, so the overlap rule must not stop it from writing `hardware`.
     - A cluster without VMs is on its way out ([#932](https://github.com/a-h-i/autark8s/issues/932)). None of these rules may refuse it.
     - Tests give several hosts `qemu:///system`. Each then needs its own.
2. **The runner.**
   - **Outcome:** a check that could not look never says `PASS`, and `--only topology-schema` works offline.
   - **Holds:** the limit, inputs on demand, the third result, the collector.
   - **Shown by:** offline with empty caches, the checks that need no network finish and print, and the rest say `NOT RUN` and why.
   - **Watch:**
     - A script of an adopter's own (`--checks`) keeps working unchanged.
     - The order of the `PASS` lines is no longer fixed. The help says it is, and tests compare it.
     - `cluster_build` builds again when a build failed. That fallback goes.
3. **The downloads.**
   - **Outcome:** no download waits for ever, and each ends in a message that says what to do.
   - **Holds:** the table above, the watch on silence, the messages, the help and the docs.
   - **Shown by:** local servers that are silent, that answer 503, 404 and 429, and one that sends an archive slowly but steadily, which must finish. Then one real run with empty caches.
   - **Watch:**
     - `kubeconform` reports a download that failed as `statusError`, as it does a kind without a schema. Only the first is `NOT RUN`.
     - A missing lock file also fails `tofu init` ([#1043](https://github.com/a-h-i/autark8s/issues/1043)), and stays a `FAIL`.
     - GitHub's `get` also serves `update` and `repo host-keys`, which gain the retry.

## Calls made without the maintainer

1. Schemas and providers are still fetched inside their checks. Which schemas are needed is known only once the manifests are built.
2. The download of a new CLI by `autark8s update` has no time limit either. It is not a check, so it is left out here.
3. Iterations 2 and 3 get their scenarios when each is next to be built.

## Left to the builder

How a script says `NOT RUN`, how the runner knows which input a script reads, and the names in the code.
