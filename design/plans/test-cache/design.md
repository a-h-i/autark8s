# Design

Status: approved 2026-12-23

## How it works

- **A test file is a mise task.** `mise-tasks/tests/<flow>/<name>` is an executable bats file, run as `mise run tests:<flow>:<name>`. `mise run 'tests:<flow>:*'` runs a flow, `mise run test` everything.
- **Its header lists what it reads,** in mise's `sources`. mise's task cache keys on the contents of those files, the test file, its tools' versions and its dependencies' keys. On a match it replays the stored output and does not run the test. A failure is never stored.
- **Bytecode is in no key.** mise keys on every file a source matches, ignored ones too, so a glob that takes Python files ends with `!**/__pycache__/**`, and `scripts/traced` requires it. In CI a task that passed and was not stored fails the run.
- **The list is traced, not guessed, at night.** An ordinary run (a pull request, `main`, the pre-push hook, a release, `mise run`) runs a task as plain bats and stores its pass. The nightly run, also when started by hand, sets `TRACED=1`: `scripts/traced` then runs each test under `strace` and fails the task that opened a tracked file its list does not hold, naming the file. `TRACED_WRITE=1` does so by hand and writes the list. **What we accept:** a pass whose list is short can be replayed until that night's run. A release stays uncached, so it cannot ship on one.
- **A folder a test lists or copies is on its list as a glob,** so a new file in it makes the test run again. **A file it looks for and does not find is on the list too,** by name or under a glob, such as a `go.work` at the root: mise runs the test when it appears. The trace holds all three to the list, but for paths git ignores. The CLI is built with `-buildvcs=false`, or Go's `git status` looks for hundreds of files that don't matter.
- **A trace that cannot be judged fails.** When the run cannot tell what is tracked, or cannot read the trace, the task fails.
- **File modes are not in the key.** A script that loses its execute bit and nothing else replays a pass until the nightly run or a release's, which use no cache. A digest of every executable file in the key reran nearly every task for each new script.
- **A test file that isn't executable fails** whatever starts the test tasks, by `scripts/check-test-modes`: mise would leave it out without a word.
- **What the machine can do is in the key:** a container engine, unprivileged namespaces, and the other commands a test skips without. A pass with skipped tests is replayed only on a machine that would skip the same ones.
- **One task per test file,** each with its own list.
- **What bats and the compilers look for beside any task is keyed once,** by `scripts/test-capabilities`: those paths are in no task's list.
- **What tests share is a task of its own,** in a file: the CLI built from the checkout, the Ansible collections, the diagrams' packages. Only the tests that use one depend on it. A task defined in `mise.toml` has the whole of `mise.toml` in its key, so these can't stay there. CI lets mise restore them: skipping a dependency (`MISE_TASK_SKIP`) takes its content out of mise's sight.
- **CI keeps the task cache between runs** with `actions/cache`. A pull request reads what `main` stored; what it stores itself, only it can read. It is saved also after a failed or cancelled run, under a key that names what it holds. Its size is capped at 256 MiB as a backstop. Before a run that passed is saved, `scripts/prune-task-cache` drops the large outputs it neither used nor made, so an entry stays near 20 MB with a long history of results. A failed or cancelled run drops none: it didn't reach every task, and the runs after it would build again what they could replay. Each entry is the whole folder, and the repository's caches share 10 GB, most of it the host-vm images.
- **A task runs its tests one at a time, and mise alone decides how many tasks run at once** (`mise run -j`). A file too long for that is split by behaviour, with its helpers in `tests/scripts/`. `check` in CI and the pre-push hook name the test tasks in their one run of mise, so one limit holds them and the checks. No bats run is parallel: the files still in `tests/scripts/` run as one task, `test-bats`, one test at a time. CI runs `mise run -j 4`.
- **A task that passes prints one line.** A failing one prints all its output. What that hides, the skipped tests and `traced`'s notices, `traced` writes to `.cache/test-notes/`, an output of the task, so a replay restores it. `scripts/list-skips` prints them in one list, at the end of `mise run test` and as a CI step.
- **What cannot be traced is uncached.** Such a task, one that runs in a container or `traced`'s own tests, declares no `sources` and no cache and runs every time. A traced run runs it plainly and says so.
- **A dead `strace` is no result.** In a traced run, a trace without the end of its command is run once more; a second death fails the task.
- **Two runs use no stored result:** one each night on `main`, traced, for short lists and for what no list sees (environment, network, time), and one in the release workflow before anything is published.

Tracing costs time: 25 to 45% on `network-activate`, a rough figure. The macOS workflow starts for a change under `mise-tasks/` too.

## Where each test goes

A task sits under the flow it serves, what someone is doing, not the kind of code it tests.

| Flow               | Tests                                                                                                                                                                                                                                                                                                                   |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manage-hosts`     | install-play-\*, install-follow-logs, install-guard, install-kickstart, install-prepare-jump, reboot-play, network-activate, network-preflight, network-render, nftables, api-proxy, alloy-role, trust-roots-role, smart-selftest, storage-ops, storage-plan, host-capacity, host-packages, prove-mirror                |
| `manage-clusters`  | cluster-add, kubernetes-clusters, build-iso, prove-public-reply, helm-values-refs, dns-components, ingress-dns, observability-settings, alloy-overlays, trust-roots-component                                                                                                                                           |
| `manage-projects`  | check, doctor, inventory, outdated, requirement-data, example-keys                                                                                                                                                                                                                                                      |
| `release-platform` | adi-release-gate, build-adi-archives, build-release, cut-release-branch, last-release, notes-to-main, package-units, prepare-adi-release, prepare-release, publish-deb, publish-key, publish-oci, publish-rpm, release-gate, release-latest, update-reference, verify-release-tag, verify-rpm-repo, scan-cluster-images |
| `develop-platform` | changed-workflows, e2e-run, enter-hook, go-coverage, host-vm-repo, lib, pre-commit, pre-push, run-tests, setup, traced                                                                                                                                                                                                  |

## Iterations

1. **The mechanism, on two tests:** `reboot-play` (Ansible) and `helm-values-refs` (the CLI and the manifests); the shared tasks they need, `scripts/traced`, the cache in CI, the nightly and the release run. Done when its [scenarios](iterations/1-mechanism-scenarios.md) hold.
2. **Every other script test,** moved flow by flow, starting with `manage-hosts`. CI's own runs show the cost: a cold `check` and one with replays, beside `main`'s. Done when `tests/scripts/*.bats` is empty but for what can't be traced, the same tests run by name and number, and a pull request of pages only runs no script test it does not affect.
3. **`check.bats` split by what its tests read,** only if iteration 2 shows it runs too often: it holds 250 tests and reads most of the repository.
