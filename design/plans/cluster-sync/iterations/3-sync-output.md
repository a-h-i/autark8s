# Cluster sync through shared output parts

Status: approved 2027-01-02 by the clusters and CLI leads

Keep the preview before the list, the quorum checks, grouped DNS writes and separate deletes after the machines. Keep order, guards, question, streams and exits.

- `clustersync` turns facts and DNS actions into `output.Change` values. The upgrade strategy names the pace and supplies the version field. Keep each zone’s delegation and grants together. Distinguish adopting a record, deleting one and dropping only its marker. Keep alias advice.
- Pass every file. Reuse the saved-file conversion planned in #2481. Only sync sets a limit of five where the terminal groups changes. Above five show counts by action. Always name removals and losses. Without a limit, with `--verbose` and in the trace, name every file.
- OpenTofu’s summary returns changes in order. A stopped VM gets `Start` (“start”, then “started”). `Restart` stands alone or accompanies VM replacement. Keep BOOTSTRAP, CUT OFF, ANSWER NO and fallback addresses. Each removed or replaced disk gets `Loses` and its own line. An ISO carries no loss. Use the same kind, name and host field in plan, warning and end.
- `syncplan` supplies numbers and blocking dependencies. Every runnable sync step carries changes while the first step selects the list format. Messages alone have no number or question. Strategies own advice. Only the terminal lays out changes.
- `planrun` sends parts to both visitors as the run proceeds. File and DNS results follow each completed action. Keep tool streams separate. For incomplete multi-step runs, `output.End` replaces `planrun.end` and `syncplan.Plan.Ended`. Each entry holds the step, state (done, failed, held or not started), blockers and original error. `output` defines the states. Keep the summary on stderr and `Closing` messages on their current streams.
- `synctrace` admits known fields before reusing terminal list layout. Keep facts, commands, question, answer and live step events. Omit messages, secrets, quoted tool output and duplicate summaries. Pass intact errors through `letin.go`. Record quorum outcomes alone.

## Before and after

Expected changes to `TestSyncListsWhatItWillDoAndAsksOnce`. Its existing file is stale.

```diff
 ci: 4 changes

- 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time
+ 1. Kubernetes, one component and one node at a time
+      update Kubernetes (version v1.36.8 -> v1.37.4)
  2. DNS
-      zone ci.infra.example.com made and delegated
-      write api.ci.infra.example.com A 203.0.113.6
- 3. Files: 1 written
+      add zone ci.infra.example.com (delegate to its name servers)
+      add A api.ci.infra.example.com (address 203.0.113.6)
+ 3. Files
+      update kubernetes/ci/cluster-vars.yaml
  4. Machines    after 1, 2
-      make small-worker-2 on h6
-      change the config of small-worker-1
-      DELETE small-worker-1's data disk `fast` on h6
+      add node small-worker-2 (host h6)
+      update machine config of small-worker-1
+      LOSES DATA: remove data disk `fast` of small-worker-1 (host h6)

 What needs a step that fails is held, and the rest goes on.

-this deletes volumes of ci:
-    small-worker-1's data disk `fast` on h6
+warning: this deletes volumes of ci:
+    data disk `fast` of small-worker-1 (host h6)
   make sure no valuable data is left on these disks before you apply
 upgrade ci to Kubernetes v1.37.4 and then make these changes? [y/N]
```

Keep exact wording changes in `cluster_sync_list_test.go` and `tests/e2e/upgrade.sh` in one text-only commit. The second branch to merge rebases over the shared grouping and `output.List` changes and removes `Step.Lines`, `Plan.List` and `LegacyList`.
