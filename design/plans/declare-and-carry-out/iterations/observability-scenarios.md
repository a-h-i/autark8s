Status: approved 2027-01-02 by the maintainer

# Observability · State the change, then sync

All six commands show the numbered change, ask once (`[y/N]`), report what changed and give the next steps. No, or no terminal without `--apply`, leaves every file alone. With `--apply` I see the same plan and result without the question.

In each case I can compare what Flux would apply before and after the command. Except for removal in 3, even if I push early, the running cluster keeps its address, passwords, senders, periods and alert routes. The Slack Secret itself can change. Read **3, 5 and 6** closely for the risks of a missed step.

## 1. The sync warns me before it shortens a period

_PR 1 · Command test for both commands, also `tests/e2e/run full` for set and the store upgrades._

Given `mon` runs the ingest and `prod` keeps logs for 30 days, when I run `autark8s observability retention set prod logs=7d`, then only the topology of `prod` changes. I see `autark8s cluster sync mon`, then commit and push.

Only that sync warns me before it asks that logs of `prod` older than 7 days will be deleted (was 30). It writes the periods for every LGTM. I get the same warning if I edit by hand or use `retention unset prod logs` to fall back to 7 days. A project default changes only the project setting. Without LGTM I hear that the period has no effect yet.

## 2. I can fill in Slack before alerts go there

_PR 1 · Command test and `tests/e2e/run full`._

Given `prod` has no destination, when I accept `autark8s observability slack add prod`, then I get only an empty place in the encrypted Secret and its entry in the stack. The instructions say to fill in the webhook, run `autark8s cluster sync mon`, then commit and push. Even filling it in leaves the route alone until the sync. After the push the alert reaches only the webhook of `prod`.

## 3. I must sync before pushing a Slack removal

_PR 1 · Command test._

Given `prod` sends to Slack, when I accept `autark8s observability slack remove prod`, then its webhook goes and the others stay. With the last webhook the Secret and its entry go too. The route still needs the missing webhook. The last three lines read:

```text
next: `autark8s cluster sync mon`
next: commit and push
warning: if you push before that sync, prod has no Alertmanager until you push the sync
```

`autark8s check` fails in between. After the sync it passes and `prod` keeps an Alertmanager with no Slack destination.

## 4. A change that cannot work stops before the question

_PR 1 and PR 2 · Command tests._

Given one of these conflicts, when I try the change, then the command names the conflict, fails without asking and leaves every file alone, even with `--apply`.

- PR 1. My patch blocks a retention change, or one name in `slack add hosts typo` is no tenant.
- PR 2. I try to unset while a cluster lists LGTM, lists Alloy by hand or has its own addition to Alloy. A move that would strand an addition stops too.

A fault in the DNS provider waits for sync. It cannot stop me stating a valid change.

## 5. One push serves all my senders

_PR 2 · Command test across clusters, also `tests/e2e/run full` for one cluster and a host._

Given `prod` and `dev` state signals, `ci` states none and I have a host, when I run `autark8s observability set --cluster mon`, then I see the new address and every existing password file that will send there before I answer. I see no secret values. Yes changes only the ingest in `autark8s.yaml`. I follow these instructions:

```text
ci states no signals and sends nothing: autark8s cluster signal add ci <signal>
1. `autark8s cluster sync mon`
2. `autark8s cluster sync dev`
3. `autark8s cluster sync prod`
4. commit and push
5. once Flux has applied it: `autark8s host configure host-1`
```

If `mon` does not exist I get `autark8s cluster add mon` first. The syncs tell me what LGTM still needs, what passwords they make and which senders or tenants go. I finish any missing setup and sync again before pushing. The one push carries the shared address and all the passwords the ingest needs. Once it has applied them I configure the host without another push.

## 6. My hosts alone can bring up LGTM

_PR 2 · Command test._

Given only hosts send, they have no password and everything else LGTM needs is ready, when I set the ingest to `mon` and sync `mon` as an admin, then that sync makes the hosts' password, adds it to the ingest's list and lists LGTM in the same run. It names both files and says the hosts send after the push and `host configure`. If I stopped between the files, the next sync finishes the list with the same password. Even without a key to open it, no sync replaces it.

## 7. I can move my hosts without a cluster

_PR 2 · Command test._

Given only `host-1` and its password, when I run `autark8s observability set --url https://logs.example.net`, then before the question I see that address and `ansible/inventory/group_vars/hosts.sops.yaml`. Yes leaves the password alone and tells me to commit and push, then run `autark8s host configure host-1`. There is no cluster to add or sync. With no password the outside ingest's operator supplies it.

## 8. I stop all sending in stages

_PR 2 · Command test._

Given `dev`, `prod` and my host send outside the project, when I run `autark8s observability unset`, then I see “All sending will stop” before I answer. Yes removes only the ingest. I sync `dev` and `prod`, commit and push once, then run `autark8s host configure host-1`. The syncs warn about losing Alloy and keep my credentials. The host goes on sending until I configure it.

## Approved scenarios affected

Numbers belong to the suites in `cli/tests/ingest`. Setup changes are marked separately.

- Retention command 1 · Check effective periods after the ingest sync, including the other stack.
- Retention command 2 · Check fallback after sync.
- Retention command 3 · Move the deletion warning and its timing to sync.
- Slack 5 · Expect the gap and check failure until sync, including the last removal.
- Observability 2 · Check the address, Alloy and project checks after the named syncs.
- Observability 4 · Sync after dropping and restoring the ingest.
- LGTM 1 · Sync to make the folder, name missing settings and list the filled stack.
- LGTM 2 · Replace waiting for a host command with scenario 6. Include hosts in the ready stack and start the keyless case with an unreadable password.
- LGTM 3 · Only sync after set makes the folder or reports missing files.
- LGTM 4 · Sync the new ingest to start its folder, then sync the old cluster and check that its stack stays as it was.
- Tenants 1 · Sync the ingest to add a tenant. Repeating set leaves the generated files alone.
- Passwords 1 · Keep the writer test isolated from the hosts password made in receiver setup.
- Passwords 2 · Before the receiver exists, use a writer sync and host setup to make passwords.
- Passwords 3 · Start without the hosts password even though receiver setup now makes it.
- Passwords 5 · Start without the password and preview password writes on sync. Set previews the statement.
- Passwords 8 · Look for missing external credentials at sync and host setup.
- Passwords 9 · Include the hosts when an admin syncs the receiver.
- Passwords 11 · Keep the warning before set asks. Sync the old address in setup.
- Cluster signal 1–3, 5 and 8 · Sync the sending project in setup wherever it relies on set.
- Observability 5 · Sync in setup before testing the existing refusals.

In `mise-tasks/tests/manage-hosts`, Alloy password 3 can use set instead of a hand edit in setup. Its host still makes the password before the cluster exists. Alloy ingest 1, 2 and 5 still use configure after set and unset. Neither suite changes its expected host behaviour.

## What is deliberately left out

Keep existing coverage of invalid periods, custom routes, key permissions and project upgrades. Leave stale edits, repeated commands and interruption at the actual write to builder tests. Check recovery in 6 by starting with only the password. For every sync warning compare the same change made by hand. Keep the existing password warning on an address change at both set and sync.

## What no test can show

Command tests show the files ready to push. They cannot show when Flux applies them or whether an operator waits. At acceptance show the ordered output and the live alert, store and host results. Review the Slack renderer for the early-push gap. We do not induce it live.

`retention unset`, `slack remove` and the complete sequence after `unset` are not run live. Neither are several clusters or hosts as sole senders. In `tests/e2e/full.sh` the builder must sync before retention checks (PR 1) and expect LGTM's missing settings only from sync (PR 2). Keep host-stops isolated. It configures the host and discards the project edit so cluster metrics continue.

## Decisions

- Use the wording above for the warnings and next steps. Sort senders by name after the ingest. List each once, even if the ingest sends too.
- With an outside address omit the ingest sync. With no senders still name the ingest sync if there is one. Omit host setup when there are no hosts.
- If LGTM is waiting, have sync name the missing setup and repeat the sync instruction. Hold the push until the stack is listed. Wait for the ingest to accept the new passwords before configuring hosts to avoid losing the first logs.
- When no cluster lists signals but the project has a cluster, both `set` and `unset` name one sync to update the shared address. Use the ingest’s cluster, otherwise the former ingest’s cluster, otherwise one existing cluster.
