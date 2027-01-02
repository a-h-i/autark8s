# One way to judge a live run

Status: draft

“Are all the nodes Ready?” has one Go function. The caller supplies the expected names. The function owns the command, reads the answer and names every missing, extra or unready node.

## What a run shares

One module, `tests/go.mod`, keeps the proofs independent of product code. Build each live program once and run it directly, without caching a pass. Unknown or empty selections fail. Use `go test` offline.

- **The public harness** runs commands and waits for answers. For one question it can start a child, wait for the readiness signal the question specifies, then stop and reap it on exit. Both the OIDC listener and `kubectl port-forward` need this. An early exit fails the observation. No pooling or automatic restart.
- **Questions** about a cluster or a store use the harness. Each takes a command result or asks afresh. A pure reader extracts facts. A pure check lists differences from independent expectations. Neither knows how the run made a fault.
- **The run** calls questions in order. It shows a deliberate fault took effect before asking the usual question. Neither trial needs a suite framework.

A separate package adds store queries, readers and checks using the existing runner and wait without changing the harness. A question may send its own probe once, such as a trace. Retries look for that same trace.

Prefer JSON. Runbooks rely on the tables of `talosctl etcd members` and `status`. Use one strict reader per table with recordings from 1.14 and 1.15. An unknown header or column is a permanent read error. Defer a Talos client until a check needs a field the table lacks.

Ask once or **wait for yes**. Retry both **no** and **could not ask** through a reboot under one deadline. Permanent errors such as a missing tool, invalid flag or rejected credentials stop immediately. Report the last answer with its differences or error.

A refusal requires the expected status and reason. **To show something never happened**, read back to before the start of the period and require the same record to show another event at the end. Keep the start fixed across retries. A quiet host needs a fresh control in each store. Missing evidence fails. Polling can miss events, so omit an interval check.

## What survives a run

- **On the machine**, write all logs from setup through cleanup, including each attempt's raw stdout and stderr, to a folder only the user can read. Save consoles before removing resources. On failure the last line names the folder. After cleanup the runner discards a pass's logs and prunes completed failures to the newest three per test, as [kind](../../../tests/kind/lib.sh) does.
- **Exception.** Never save a stream that can carry credentials still usable after cleanup. The OIDC leak check reads the user's journal and process arguments, which can include unrelated credentials. Check those in memory. Keep the ID token from `oidchelper signin` and signing keys out of logs too. Name each omission and keep the verdict.
- **Reports and CI downloads** contain only fields the question names as safe, even on error. Keep a safe log of every step in CI for 30 days, pass or fail. [The token check](../../../scripts/test-log-check) excludes a matching file and fails the job without printing the token. An incomplete scan prevents upload. The private folder is never uploaded. See [#2473](https://github.com/a-h-i/autark8s/issues/2473).

## The two trials

**Talos upgrade.** Bash owns the VMs and runs the page's commands verbatim. One helper in `tests/e2e/lib.sh` passes each step to Go.

| Input                  | What Bash supplies                                                                                                       |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| Step                   | Exact name, expectations and an absolute deadline set from `E2E_STEP_SECONDS` before the command                         |
| Command result, if any | A fresh private directory under `E2E_WORK` containing `stdout`, `stderr` and `status`, separate from the printed command |
| Further reads          | The `E2E_ADOPTER` executable for the project environment and the `KUBECONFIG` and `TALOSCONFIG` paths                    |

Go judges that result without repeating the change, checks the booted versions and membership, and waits for readiness. A command that never started or timed out fails the step. Bash saves the streams with the run's logs before removing the work folder.

**OIDC.** Bash keeps the lock and preflight, reusing `dev-platform/tests/lib/` for installation checks, images, trust and namespace access. Go leads, calling `oidchelper` for sign-in and verification and `s3helper` for connection counts with a loopback control. It distinguishes the product's 75-second timeout and recorded service failure from a harness timeout, which always fails.

A dev platform fixture beside the harness replaces the engine lifecycle in `oidc-live` in the same change. Five Bash copies remain. Each run that moves removes its copy. Drop the Go version if the trial fails.

## Who cleans up

Both programs use [scripts/test-slice](../../../scripts/test-slice). Its watcher stops the scope when the program dies. A late scope can miss its watcher. A nested run can share its parent's scope. Either can leave children behind. Both trials require a mode that confirms a fresh scope and watcher before work starts, even inside the slice.

On interruption Bash sends TERM and waits longer than Go's bounded cleanup before KILL. Go stops local command groups, including SSH, and reaps children on cancellation or timeout. Bash waits for the scope to empty. It registers a separate, bounded exit trap before setup for resources outside the scope.

- **Talos.** Unless `--keep`, remove `E2E_NS` with its servers and networks, `E2E_WORK` and `$E2E_RUNS/cp-$E2E_NS`. Retain the `.pid` and `.work` records until removal succeeds.
- **OIDC.** Under the lock, rerun the fixture against `.cache/oidc-live/state` to remove `oidc-live-a` and `oidc-live-b` with their servers, then the user's test CA. Bash compares trust with `store-before`, removes private state and work files, restores the engine socket and stops the sudo keeper.

Before other runs move, send SIGKILL to each Go program mid-step with a child and real resources present. Require a failed run and its private logs. Independently verify an empty scope and no leftover units, links, containers, trust changes or working files. Cleanup failures fail the run and name what remains.
