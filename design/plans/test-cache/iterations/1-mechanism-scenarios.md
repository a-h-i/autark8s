# Iteration 1: the scenarios

Status: approved 2026-12-23 (Ahmed: go ahead when the proofs work, and merge on green checks and a passing review)

Read 1 to 4 one by one: they keep a cached pass honest.

## A pass can be trusted

1. **Given** a test whose list lacks a file it reads, **when** it runs on Linux, **then** it fails, names the file and says how to add it, and no pass is stored. Shown with `adi/` taken out of the CLI build's list.
2. **Given** a test that passed, **when** the content of any file on its list, the test itself, or the CLI it uses changes, **then** it runs again.
3. **Given** a test that failed, **when** it is run again with nothing changed, **then** it runs again and fails again.
4. **Given** a stored pass, **when** the nightly run or the release's run starts, **then** every script test runs, and none is replayed.

## A pull request waits for less

5. **Given** a result stored by `main`, **when** a pull request changes only pages, **then** the two tests are replayed in CI, and the log says so.
6. **Given** a result stored in one checkout, **when** the pre-push hook checks a copy of a commit with the same contents, **then** the tests are replayed.
7. **Given** a stored pass, **when** a comment or an unrelated task in `mise.toml` changes, **then** the tests are replayed.
8. **Given** a change to the CLI, **when** the tests run, **then** `helm-values-refs` runs and `reboot-play` is replayed.

## Nothing is lost

9. **Given** the repository after the move, **when** `mise run test` runs, **then** the same tests run as before it, by name and number, and one failing test fails the command.
10. **Given** a contributor working on one test, **when** they run it by its task's name or give its file to `mise run test`, **then** only it runs. The macOS workflow's input for one file works for both kinds.
11. **Given** a test file with a shellcheck or a format error in its new place, **when** the checks and the pre-commit hook run, **then** it is found as before.
12. **Given** a machine without `strace`, **when** a test runs, **then** it runs untraced and says so in one line. On Linux in CI, a missing `strace` is a failure.

## Shown by a run, not a test

- 5, in GitHub Actions: a second run on the pull request replays both tests.
- 4, by starting the nightly workflow by hand on the branch, before the merge.
- What `main` stores being read by another pull request can be seen only after the merge.
