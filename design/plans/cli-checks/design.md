# Design

Status: approved 2027-01-01

Why it is so, and what was rejected, is in [decisions.md](decisions.md).

## Goals

- The topology faults that [iteration 1](#iterations) names are refused by `autark8s check` and by the commands they matter to, and no longer only by OpenTofu.
- `PASS` means that the check looked at everything it should.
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
- **A semaphore, not `errgroup`**: a check takes its place after its input is ready, so waiting for a download costs no place. It is the buffered channel the builds use today, shared by both, so there is no new dependency.
- **Inputs are prepared once, and only when a chosen check reads them**. There are two: a cluster's tree, which needs the platform's release, and what kustomize builds of it. Eight checks read them. The others start at once.
- **Three results**: `PASS`, `FAIL` and `NOT RUN`, the last with its reason. `NOT RUN` makes the command fail, as `FAIL` does.
  - **A check still looks at what is there,** such as the other clusters. When it passes and one of its inputs was missing, the runner makes that `NOT RUN`. A `FAIL` stays a `FAIL`.
  - **A fault in the project is a `FAIL` of `kustomize`,** as today: a folder that does not build, a release with a bad signature. What could not be fetched is no fault, so `kustomize` is then `NOT RUN` too.
  - **In doubt it is a `FAIL`.**
- **What is printed**: a line for each check as it ends, then the findings in name order, then the summary. After Ctrl-C the lines already printed stay, and the findings of the checks that ended follow.
- **When nothing was printed for 10 s,** the collector names the checks still running, on stderr. It covers every wait and retry, also those inside a tool, which we can't see.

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
- **The help and the docs say** which hosts a run needs, what is cached, that modules are not, and which checks need no network. [git-hooks-and-ci.md](../../../docs/project/git-hooks-and-ci.md) has most of it, without the modules.

## Iterations

Each is one pull request. 1 stands alone, and 3 builds on 2.

1. **Topology rules through the facade.**
   - **Outcome:** a fault that only a plan refuses today is refused while the operator edits, or before a command changes anything.
   - **Holds:** these rules. `check` refuses them all. A command refuses what the table says, and gives the warning line of [#2254](https://github.com/a-h-i/autark8s/pull/2254) for the rest.

     | Fault                                                          | `cluster sync` and `cluster add` refuse it when | A host playbook command refuses it when it acts on |
     | -------------------------------------------------------------- | ----------------------------------------------- | -------------------------------------------------- |
     | A cluster's exclusive vCPUs outnumber a host's exclusive cores | it is this cluster                              | that host                                          |
     | A host's core is exclusive and shared                          | this cluster has a VM there                     | that host                                          |
     | A VM's disk is in a pool its host does not have                | it is this cluster's VM                         | that host                                          |
     | A cluster has VMs on two hosts and is on no vSwitch            | it is this cluster                              | one of those hosts                                 |
     | Two hosts have one `libvirt_uri`                               | this cluster lists one of them                  | one of them                                        |
     | Two clusters have exclusive VMs on one host                    | this cluster is one of them                     | that host                                          |

   - **Pages corrected:** [topology.md](../../../docs/project/topology.md) ("Rules the module checks" and "Rules the checks enforce"), [hosts.md](../../hosts.md) (the row on cores) and [add-a-host-to-a-cluster.md](../../../docs/runbooks/add-a-host-to-a-cluster.md). OpenTofu keeps its own rules as the last guard.
   - **Release note:** it says what a project may have to change before its next sync: where two clusters have exclusive VMs on one host, set those of one cluster to `cpu_pool: shared`; where two hosts have one `libvirt_uri`, give each its own.
   - **Shown by:** [its scenarios](iterations/1-topology-rules-scenarios.md).
   - **Watch:**
     - It starts from #2254, which changes the same function.
     - The edits of a cluster's DNS and signals, and the `observability` commands, read the cluster through the same function as sync. They only warn.
     - The vSwitch rule counts the hosts that have VMs, not those listed: a move lists two for a while.
     - `host pull` repairs a host file, so the overlap rule must not stop it.
     - A file with a fault of its own is not compared with others, or a broken host file reads as "no such pool".
     - A cluster without VMs is on its way out ([#932](https://github.com/a-h-i/autark8s/issues/932)). None of these rules may refuse it.
     - Shared test data breaks two rules: several hosts with `qemu:///system`, and VMs in `vms` on hosts without a `storage` block.
2. **The runner.**
   - **Outcome:** a check that missed an input never says `PASS`, and `--only topology-schema` works offline.
   - **Holds:** the limit, inputs on demand, the third result for trees and builds, the collector.
   - **Shown by:** with the platform's release out of reach, the checks that don't read it finish and print, and the eight that do say `NOT RUN` and why.
   - **Watch:**
     - `platform.go` reports every failure of `cosign` as "no valid signature". An outage has to be told apart.
     - An adopter's own script (`--checks`) keeps working unchanged, so `cluster_build` still builds what was not prepared.
     - The order of the `PASS` lines is no longer fixed. The help says it is, and tests compare it.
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

How a script says `NOT RUN`, how the runner knows which input a script reads, and the names in the code.
