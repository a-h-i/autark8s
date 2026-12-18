# The CLI's architecture: iterations

The parts of [the plan](README.md). Each is one pull request, and updates this page.

- **Order:** 1, 4 and 5 were built side by side and are merged. 2 follows 1 and 5, 3 follows 2, and 6 comes last, as it moves code the others change.
- **The tests are static.** 2 and 3 also need a run on a real host and cluster.

| #   | Iteration         | Holds                                                                                                                                                                             | State          |
| --- | ----------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------- |
| 1   | Re-encryption     | Secrets compared with their rule; `sops render --check` names each that differs; `project` re-encrypts and `report` only prints; an admin's name that broke `.sops.yaml`          | merged         |
| 2   | Pinned tools      | `tool.For` returns mise's error; one context and environment per command; `host unlock` with the pinned `sops`; direct SSH in `hardware.go`; one rule for a host's name           | in review      |
| 3   | `cluster add`     | One staged write that includes the files `cluster sync` renders; the verifier called inside `AddCluster`; the rollback's errors reported; the storage error names `host pull`     | waits for 2    |
| 4   | `update`          | The state saved before the first step; a failed step or commit keeps its files; `--yes` passed to an older CLI                                                                    | merged         |
| 5   | `Session.Confirm` | One method for `--apply`, the terminal check and the answer, in the six places that ask                                                                                           | merged         |
| 6   | Ownership         | One owner each for project paths, host files and module sources; the GitHub client and the verifier out of `update`; `host pull` on `drives: []`; file modes; this folder removed | waits for 3, 4 |
