# Design

Status: approved 2026-12-23

## How it works

- **A test file is a mise task.** `mise-tasks/test/<area>/<name>` is an executable bats file, run as `mise run test:<area>:<name>`. `mise run 'test:<area>:*'` runs an area, `mise run test` everything.
- **Its header lists what it reads,** in mise's `sources`. mise's task cache keys on the contents of those files, the test file, its tools' versions and its dependencies' keys. On a match it replays the stored output and does not run the test. A failure is never stored.
- **The list is traced, not guessed.** `scripts/traced` runs the test under `strace` and fails it when it opened a tracked file the list does not hold, naming the file. It writes the list too, on request. A test can start to read a new file only after something it already reads has changed, and that change makes it run again, traced.
- **One trace per test file.** One `strace` following the whole suite is a bottleneck.
- **What tests share is a task of its own,** in a file: the CLI built from the checkout, the Ansible collections, the diagrams' packages. Only the tests that use one depend on it. A task defined in `mise.toml` has the whole of `mise.toml` in its key, so these can't stay there.
- **CI keeps the task cache between runs** with `actions/cache`. A pull request reads what `main` stored; what it stores itself, only it can read.
- **Two runs use no stored result:** one each night on `main`, for what no trace sees (environment, network, time), and one in the release workflow before anything is published.

Without `strace` (macOS) a test runs untraced: the list is used and not checked. Linux's run holds for the list.

## Iterations

1. **The mechanism, on two tests:** `reboot-play` (Ansible) and `helm-values-refs` (the CLI and the manifests); the shared tasks they need, `scripts/traced`, the cache in CI, the nightly and the release run. Done when its [scenarios](iterations/1-mechanism-scenarios.md) hold.
2. **Every other script test,** moved by the tool, grouped by area. Done when `tests/scripts/*.bats` is empty, the same number of tests run, a cold run in CI is within 10% of today's, and a pull request of pages only runs no script test it does not affect.
3. **`check.bats` split by what its tests read,** only if iteration 2 shows it runs too often: it holds 250 tests and reads most of the repository.
