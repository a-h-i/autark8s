# Findings

Measured on 2026-12-23 with mise 2026.12.12, at `3c13819a`.

## Where the time goes

- `check` took 880 to 1112 seconds in four pull requests' runs (51239548405, 51239146893, 51236413406, 51234302841).
- In run 51240952624 the script tests took 708 seconds; the next longest task, `lint-shell`, took 250.
- 1035 tests in 64 files, 1790 seconds of test time in a local run with 24 jobs: `install-play` 32%, `network-activate` 15%, `check` 10%, `publish-deb` 8%, `dns-components` 4%, `reboot-play` 2%.
- 810 commits of the four weeks before, replayed against sources mapped by hand: a mean of about 35% of the test time would run, a median of about 20%. An estimate. 22% of the commits change only Markdown.

## What mise's cache does

- A stored result is restored in another checkout path, in 0.2 seconds. A failed run is not stored.
- Any edit to `mise.toml`, a comment too, invalidates a task defined in it and every task that depends on it. A file task does not have this.
- When a dependency is skipped with `MISE_TASK_SKIP`, the task that depends on it runs uncached. CI's `check` skips both dependency tasks on a warm cache today.
- A `command_inputs` command's output is in the key: the task runs again when it changes, and is replayed when it changes back.

## What strace shows

- Alone, `reboot-play` took 30.7 seconds traced and 30.0 untraced, `helm-values-refs` 9.1 and 6.0, `last-release` 2.4 and 2.5.
- With `adi/` left out of the CLI build's list, a prototype of `scripts/traced` failed the run and named the files.
- All 1035 tests pass traced, those that start containers (`publish-deb`, `publish-rpm`) or a network namespace (`nftables`) included. They open 1912 of the 2708 tracked files; 138 Markdown files are never read, but some of `design/` is.
- One `strace` over 8 parallel jobs is slow: 917 tests took 273 seconds, on a machine busy with other work. What a container reads through a daemon is not in the trace: not checked.
- Every test that uses `tests/scripts/setup_suite.bash` reads some 350 files of `cli/` and `adi/`, since it builds the CLI. Outside `check`, `publish-deb` and `publish-rpm`, which were not looked at, 9 files run that CLI; others build their own.
- Files looked for and absent, once ignored paths and the folders on the list are left out: 3 for `helm-values-refs`, 2 for `reboot-play`, 293 for the CLI's build with Go's version stamping, nearly all from its `git status`. A source that does not exist is accepted by mise, and its appearance makes the task run.
- `reboot-play` opens 2 of the 136 files of the host collection.
- With `--decode-pids=pidns`, 200 processes started in a container took 8.1 seconds in place of 0.4, on a machine with 5800 threads (2026-12-27, strace 7.3; `src/pidns.c` searches the same way in 6.19, which CI installs, and in 7.4).
- Doing without that option was tried and given up (#1591). Without it the log doesn't say which process started which inside a container, so nor which folder a relative path is in, and three attempts to work it out each let a read pass unseen.

## Seen beside the plan

- `check-fixture` in `mise.toml` reads `adi/`, which its `sources` do not list, so the pre-push hook skips it when only `adi/` changed.
