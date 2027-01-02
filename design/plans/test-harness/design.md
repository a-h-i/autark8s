# One way to judge a live run

Status: draft

One Go function asks “Are all the nodes Ready?” Given expected names, it runs the command and reports every missing, extra or unready node.

## What runs share

`tests/go.mod` keeps proofs independent of product code. Build live programs once per run. Invoke named steps directly, rejecting empty or unknown selections. Never replay a pass. Use `go test` offline.

- **The harness** runs commands and waits. For one question it can start a child, await the question's readiness signal, then stop and reap it. This serves both the OIDC listener and `kubectl port-forward`. Early death invalidates the observation. No automatic restart.
- **Questions** take results or ask afresh. Pure readers extract facts. Pure checks compare them with independent expectations. A store package adds queries, readers and checks without changing the harness. Send a probe once and retry reading that same trace or line.
- **The run** orders questions and proves a deliberate fault took effect before asking the unchanged check. Neither trial needs a suite framework.

Ask once or **wait for yes**. Retry **no** and **could not ask** under one deadline. Report the last answer and reason. Only errors no retry can fix, like missing tools or invalid flags, are always permanent. Callers name others per question. Access can fail transiently during reboot. Check which system and boot answered.

A refusal requires its expected status and reason. **To prove absence over time**, read back before the fixed start and require another event in the same record at the end. Each store needs its own control. Gaps fail. Neither trial needs interval polling.

## Talos upgrade

Bash owns VMs and runs ordinary page commands verbatim. One helper in `tests/e2e/lib.sh` hands Go each step.

| Input                     | What Bash supplies                                                          |
| ------------------------- | --------------------------------------------------------------------------- |
| Step                      | Exact name and deadline from `E2E_STEP_SECONDS`, reserving time for checks  |
| Expectations              | Values or paths to earlier facts and records the run saves under `E2E_WORK` |
| Completed command, if any | Private `stdout`, `stderr`, `status` and optional sync trace                |
| Project access            | `E2E_ADOPTER` executable, `KUBECONFIG` and `TALOSCONFIG` paths              |

Go never repeats a change to judge it. **Go owns a command it interrupts.** It starts it, observes progress, makes the fault, verifies the intended interruption and checks the resulting state. A harness timeout always fails.

The Talos trial will add a signal to the CLI alone on `Child`, since `Stop` signals the whole group and would hide a surviving `talosctl`.

Prefer JSON. Read `talosctl etcd members` and `status` with one strict reader per table and 1.14 and 1.15 recordings. Unknown headers or columns are permanent errors. Ask each control plane separately. Require agreement on voters and leader and unchanged member IDs. No Talos client needed.

**One node at a time.** Record one host's HAProxy journal from before the step through its end. Require one process, no reload or suppressed entries, and only the `kubernetes_<cluster>` backend for the evidence. Each control plane must go DOWN at least once and recover before another goes down. Include the worker by timestamped ping from its host. Allow for detection delays on both paths by requiring a gap larger than the measured margin. Check boot IDs separately.

Collect the first recording and measure those delays before writing the reader. Observe pod readiness times in that run. This evidence alone cannot show that sync waited for pods and disruption budgets.

## OIDC

Bash retains the lock and preflight, reusing `dev-platform/tests/lib/` for installation checks, images, trust and namespace access. Go leads, using `oidchelper` for sign-in and verification and `s3helper` for connection counts with a loopback control. It checks the product's 75-second timeout and recorded service failure.

A Go fixture beside the harness replaces the `oidc-live` engine lifecycle in the same change. Five Bash copies remain. Each migration removes one. Drop the Go version if the trial fails.

## Logs and cleanup

- **Locally**, save all logs from setup through cleanup, including serial consoles and each attempt's raw streams, outside the work folder where only the user can read them. On failure the last line names the folder. The runner deletes passing logs and keeps the newest three completed failures per test.
- **Exceptions.** Exclude streams with credentials usable after cleanup. Check OIDC's journal and process arguments in memory because they can contain unrelated credentials. Omit signing keys and the ID token from `oidchelper signin`. Record omissions and verdicts.
- **Reports and CI downloads** hold only fields the question names as safe. CI keeps these logs for 30 days, pass or fail ([#2473](https://github.com/a-h-i/autark8s/issues/2473)). [The token check](../../../scripts/test-log-check) excludes matching files and fails the job. Incomplete scans prevent upload.

Both trials use [scripts/test-slice --run](../../../scripts/test-slice). The parent watches from outside the scope and releases the program only after it joins a fresh scope, even inside the slice.

Bash sends TERM and allows longer than Go's bounded cleanup before KILL. Go stops command groups, including local SSH, and reaps children. Bash waits for an empty scope. Its bounded exit trap, armed before setup, handles the rest.

- **Talos.** Unless `--keep`, remove `E2E_NS` with servers and networks, `E2E_WORK` and `$E2E_RUNS/cp-$E2E_NS`. Retain `.pid` and `.work` until removal succeeds.
- **OIDC.** Under lock, rerun the fixture against `.cache/oidc-live/state` to remove `oidc-live-a` and `oidc-live-b` with servers, then the user's test CA. Bash compares trust with `store-before`, removes working files, restores the engine socket and stops the sudo keeper.

Before other runs move, kill each Go program mid-step with SIGKILL while a child and real resources exist. Require failure and private logs. Independently verify an empty scope and no leftover units, links, containers, trust changes or working files. Cleanup failures fail the run and name what remains.

## Next, after #2518

In a separate pull request, run OIDC on the installed engine under the existing trusted root. Keep the live lock while other proofs stop that engine. Reserve two unique namespaces and free ranges. Limit faults and cleanup to resources the run created. Read only their signing records and use the engine journal for the timeout. Verify the anchor stays unchanged. Leave root removal and the full trust-store comparison to `ca-live`.

Move certificate replacement across an engine restart to `engine-live`, which owns its engine. Once that check moves, remove the Go engine fixture. The shared OIDC proof never stops the engine, edits its database or removes a root.
