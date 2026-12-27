# Decisions

### The sources of a test are traced with strace

- **Decided (Ahmed, 2026-12-23):** `strace` finds what a test reads; a read outside the list fails the run.
- **Why:** a list kept by hand goes stale without a sign, and a stale list is a false pass. The CLI's build reads `adi/`, which no hand-made list had.
- **Rejected:** mise's `cache.audit`. It only warns, and lists every folder a tool looked for.
- **Rejected:** lists by hand with every run on `main` uncached. It finds a false pass only after the merge, and most runs on `main` are cancelled by the next merge.

### `main` uses the cache, and a run each night does not

- **Decided (Ahmed, 2026-12-23).**
- **Why:** the trace covers files. The night's run covers the rest.
- **Added (lead, 2026-12-23):** the release workflow runs the tests uncached, since its gate accepts `main`'s `check`, which may now hold replayed passes.

### The cache alone selects tests, not `mise run --affected`

- **Decided (lead, 2026-12-23):** for the script tests, in CI and in the pre-push hook.
- **Why:** both read the same `sources`; the cache also knows a content that passed before.

### `actions/cache` carries the results

- **Decided (lead, 2026-12-23).**
- **Rejected:** mise's remote cache. Its server has no release, and it would be a service to run.

### A task runs its tests one at a time

- **Decided (Ahmed with the lead, 2026-12-23).**
- **Why:** `strace` is single-threaded, so tests in parallel under it queue. One limit, mise's jobs, needs no mechanism of ours.
- **Rejected:** parallel tests in a task, one `strace` for each, and a slot for each test (`test-slots`). It worked, and needed a `BASH_ENV` hook, a second run for what runs outside the tests and a check that every test left a trace. On 20 tests of `install-play`, 4 jobs on 4 processors: bare 78 s, one `strace` for the file 107 s, one for each test 91 s. The whole `check` cold in CI, three runs: median 1158 s against 1035 s on `main`, ranges overlapping.

### The skipped tests are an output of the task

- **Decided (lead, 2026-12-23).**
- **Why:** `--output summary` shows one line for a passing task, and hides its skips.
- **Rejected:** full output (every test's line in every run), and a list made from the log, which a replayed pass would not be in.

### No benchmark decides the move

- **Decided (Ahmed, 2026-12-23):** the pull request's own CI gives the numbers, a cold `check` and one with replays beside `main`'s. Ten per cent is no longer a limit for a merge.
- **Why:** shared runners vary by more than that, and telling such a difference apart took hours of repeated runs.

### `strace` runs in the nightly run only

- **Decided (Ahmed, 2026-12-23).** It replaces "a read outside the list fails the run" for every other run.
- **Why:** tracing every run costs time on every pull request, 25 to 45% on `network-activate` (rough).
- **What we accept:** a pass whose list is short can be replayed until that night's run finds it. A release is uncached, so it cannot ship on one.
- **Rejected:** tracing every run.

### No parallel bats, and what cannot be traced is uncached

- **Decided (Ahmed with the lead, 2026-12-23).**
- **Why:** `mise run -j` as the one limit is enough. A task whose reads cannot be traced has no list to trust, so it stores nothing.

### The trace does without strace's PID translation

- **Decided (worker, 2026-12-27; the pull request's review confirms it).** `scripts/traced` no longer passes `--decode-pids=pidns`.
- **Why:** for each process started inside a PID namespace, which every container has, strace reads the status of every thread in `/proc`, and holds all its processes meanwhile. The cost grows with the machine's threads.
- **Instead:** inside a PID namespace no working folder is trusted, as who shares or inherits it is unknown. strace shows the folder of nearly every relative path by itself. Where it doesn't, the path is looked for in every folder a process inside ever had, or could have reached by a relative change. So the trace can name a file too many. A process whose start was cut off by a kill counts as inside.
- **Added:** a repository folder that is mounted is held whole. Before, a read through a mount at another path passed unseen.
- **Left out:** reads through an overlay on the repository, as an image build makes of its context. Following them needs each process's mounts in the log's order, which the log doesn't hold for a container's processes. A task that builds an image lists the context itself.
- **Rejected:** leaving a container's processes untraced. The seccomp filter they inherit fails their calls when no tracer is there, so podman would have to start outside the trace.
- **Rejected:** a newer strace. 7.4 still searches `/proc`.
- **Rejected:** telling parents by the order of numbers. Two processes that start at once can swap, and nothing would show it.
