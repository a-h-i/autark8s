# Iteration 2: the scenarios

Status: draft by the lead under Ahmed's go-ahead of 2026-12-23

The [scenarios of iteration 1](1-mechanism-scenarios.md) keep holding for every test that moves.

## A dead tracer is not a result

1. **Given** `strace` itself dies during a traced test, **when** the task ends, **then** the test is run once more from the start, says so in one line, and only that second result counts. A second death fails the task.
2. **Given** a traced test that fails while `strace` works, **when** the task ends, **then** it is not run again.

## A cold run holds

3. **Given** a cold run of every script test beside the static checks on a 4-core runner, **when** they run, **then** one `mise run -j 4` holds the test tasks and the checks, each task running one test at a time, and no test is starved into a timeout. No bats run is parallel; the files still in `tests/scripts/` run one test at a time.
4. **Given** a run in which one script test or one static check fails, or which is cancelled, **when** the next run starts, **then** the tests that passed are replayed where GitHub allows it.
5. **Given** a file of tests moved to a task, **when** `mise run test` runs, **then** the same tests run as before, by name and number.
