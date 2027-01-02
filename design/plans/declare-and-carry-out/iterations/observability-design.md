# Design: the observability commands only state the change

**Outcome:** `observability set`, `unset`, `retention set`, `retention unset`, `slack add` and `slack remove` change what the project states and name the sync to run. Only a sync writes what follows, and only the sync warns about it. It is the pattern of `cluster signal` (#2467), for v0.3.0.

## What each command does

| Command                  | Changes                                                    | Ends with                                                                                                                           |
| ------------------------ | ---------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `set`                    | `observability.ingest` in `autark8s.yaml`                  | 1. sync the ingest's cluster, 2. sync each other cluster that states signals, 3. commit and push, 4. `host configure` for the hosts |
| `unset`                  | the same                                                   | the same without an ingest's cluster; the command itself says that all sending stops                                                |
| `retention set`, `unset` | `autark8s.yaml`, or the topology file of one cluster       | one sync, of the ingest's cluster: it writes the periods of every LGTM. Without an LGTM it says that the periods have no effect yet |
| `slack add`              | an empty place in the Slack Secret, and the Secret's entry | fill in the webhook, sync the ingest's cluster, commit and push                                                                     |
| `slack remove`           | takes the place out, and the file with the last one        | sync the ingest's cluster **before you push**                                                                                       |

- **The order after `set` matters.** Every sync writes the address that all clusters share, and each cluster's sync makes its own password and brings it into the ingest's list. So nothing is pushed until all are synced, and the hosts come last. If the ingest's cluster does not exist yet, the first step is `cluster add`.
- **New: the sync of the ingest's cluster also makes the password of the hosts,** when they have none. Today `set` makes it, `host configure` and `host install` do too, and a sync does not. Without this, `host configure` would make it after the push: the ingest refuses the hosts until a second push, and Alloy does not send refused logs again. In a project whose only senders are hosts, LGTM would not even be listed, since it waits for a first password. Before the ingest's cluster exists, the host commands go on making it.
- **They still refuse what can't work, from the project alone, before the question:** dropping the ingest while a cluster runs LGTM or adds to Alloy, a period that a patch of the person's would block, a Slack place for a name that is no tenant. A fault in DNS is now found by the sync.
- **Moved to the sync, which has them already:** data deleted by a shorter period, an Alloy or a tenant that goes, passwords that are made, LGTM and what it waits for.

**How the hosts' password is made by a sync** (agreed with Ebbe, 2027-01-02):

- No password: the plan makes it. A password that the ingest's list lacks: the plan brings it in. The two are asked apart, so a run that stopped between the files is finished by the next one. An existing password is never replaced, also where no key here opens it.
- The sync names both files, and says that the hosts send once this is pushed and `host configure` has run.
- `cluster add` and the commands that edit the ingest's cluster share this plan and may make it too. Telling them apart would add a case and help nobody.

## Three choices

1. **`slack remove` takes the webhook out and accepts a gap if someone pushes first.** The Secret is a file Flux applies, so a push before the sync leaves that tenant's config pointing at a missing webhook. The tenant then has no Alertmanager until the sync is pushed. Nothing stored is lost, the sync repairs it, and `autark8s check` fails until then. The command says so in its last line.
   - Alternative: mark the place as leaving, and let the sync take it out. No gap, but a hidden state in the Secret, and a sync that edits a file of the person's.
   - Alternative: keep writing the one config in the same run. No gap, but the one exception to "only a sync writes generated files".
   - Would change my mind: anyone who removes Slack by a script that pushes at once.
2. **`set` goes on naming the passwords a new address will be sent,** although the sync says it too. A project with hosts and no cluster has no sync, and `host configure` sends the password without a word. A password sent to the wrong address can't be taken back.
3. **No new command that syncs all clusters.** With five clusters `set` names five syncs. The project-wide sync (#443) shortens that later.

## Build

Two pull requests, one after the other, by one worker:

1. **`retention` and `slack`,** with the shared step that changes `autark8s.yaml`.
2. **`set` and `unset`,** with the list of syncs.

Each brings its pages, its release note and the changed scenarios. Proof: `tests/e2e/run full` at the commit that merges, whose stage runs all of them but `slack remove` and `retention unset` (those two, and the whole sequence after `unset`, are held by command tests; the stage has to run the syncs that the commands now name), and a smoke run from `main` afterwards. The hosts stay with `host configure` until the sync takes them in (iteration 5 of the cluster sync, with Ebbe).

**Who must act:** `set` and `unset` have been stable since v0.2.4, so a script that runs them with `--apply` has to run the syncs before it commits. The retention and Slack commands are new in v0.3, so nobody on a stable release has to act for those.

## Not shown by this

A live push between `slack remove` and the sync: the gap is read in the code of the sidecar that renders the configs, not run.
