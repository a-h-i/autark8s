# Design

Status: approved 2026-12-23

## How it works

- **A test file is a mise task.** `mise-tasks/test/<area>/<name>` is an executable bats file, run as `mise run test:<area>:<name>`. `mise run 'test:<area>:*'` runs an area, `mise run test` everything.
- **Its header lists what it reads,** in mise's `sources`. mise's task cache keys on the contents of those files, the test file, its tools' versions and its dependencies' keys. On a match it replays the stored output and does not run the test. A failure is never stored.
- **The list is traced, not guessed.** `scripts/traced` runs the test under `strace` and fails it when it opened a tracked file the list does not hold, naming the file. It writes the list too, on request.
- **A folder a test lists or copies is on its list as a glob,** so a new file in it makes the test run again. **A file it looks for and does not find is on the list too,** by name or under a glob, such as a `go.work` at the root: mise runs the test when it appears. The trace holds all three to the list, but for paths git ignores. The CLI is built with `-buildvcs=false`, or Go's `git status` looks for hundreds of files that don't matter.
- **The trace knows the repository's files wherever it runs,** also in the pre-push hook's copy, whose git index is empty today. When it can't tell what is tracked, or the trace can't be read, the run fails.
- **What the machine can do is in the key:** `strace`, a container engine, unprivileged namespaces, and the other commands a test skips without. A pass with skipped tests is replayed only on a machine that would skip the same ones.
- **One task per test file,** each traced on its own: one `strace` following the whole suite is a bottleneck.
- **What bats and the compilers look for beside any task is keyed once,** by `scripts/test-capabilities`: those paths are in no task's list.
- **What tests share is a task of its own,** in a file: the CLI built from the checkout, the Ansible collections, the diagrams' packages. Only the tests that use one depend on it. A task defined in `mise.toml` has the whole of `mise.toml` in its key, so these can't stay there. CI lets mise restore them: skipping a dependency (`MISE_TASK_SKIP`) takes its content out of mise's sight.
- **CI keeps the task cache between runs** with `actions/cache`. A pull request reads what `main` stored; what it stores itself, only it can read. It is saved also after a failed or cancelled run, under a key that names what it holds. Its size is capped at 256 MiB as a backstop. Before a save, `scripts/prune-task-cache` drops the large outputs the run neither used nor made, so an entry stays near 20 MB with a long history of results: each entry is the whole folder, and the repository's caches share 10 GB, most of it the host-vm images.
- **A task runs its tests one at a time, and mise alone decides how many tasks run at once** (`mise run -j`). One `strace` then follows one test at a time. A file too long for that is split by behaviour, with its helpers in `tests/scripts/`. `check` in CI and the pre-push hook name the test tasks in their one run of mise, so one limit holds them and the checks. While files remain in `tests/scripts/`, `test-bats` runs four jobs of its own beside them, outside that limit. CI runs `mise run -j 4`.
- **A task that passes prints one line.** A failing one prints all its output. What that hides, the skipped tests and `traced`'s notices, `traced` writes to `.cache/test-notes/`, an output of the task, so a replay restores it. `scripts/list-skips` prints them in one list, at the end of `mise run test` and as a CI step.
- **A dead `strace` is no result.** A trace without the end of its command is run once more; a second death fails the task.
- **Two runs use no stored result:** one each night on `main`, for what no trace sees (environment, network, time), and one in the release workflow before anything is published.

Without `strace` (macOS) a test runs untraced: the list is used and not checked. Linux's run holds for the list. The macOS workflow starts for a change under `mise-tasks/` too.

## Iterations

1. **The mechanism, on two tests:** `reboot-play` (Ansible) and `helm-values-refs` (the CLI and the manifests); the shared tasks they need, `scripts/traced`, the cache in CI, the nightly and the release run. Done when its [scenarios](iterations/1-mechanism-scenarios.md) hold.
2. **Every other script test,** moved by the tool, grouped by area. It starts with `install-play`, the longest: a cold run in CI beside the static checks, with one limit on the jobs of mise and bats together. The others move only when that stays within 10% of today's. Done when `tests/scripts/*.bats` is empty, the same number of tests run, a cold run in CI is within 10% of today's, and a pull request of pages only runs no script test it does not affect.
3. **`check.bats` split by what its tests read,** only if iteration 2 shows it runs too often: it holds 250 tests and reads most of the repository.
