# Iteration 2: the runner, scenarios

Status: approved 2027-01-01 by the line lead, under the go-ahead the maintainer gave for this plan

```text
Scenario: a check that needs no network does not wait for it
  Given a project with a cluster on Flux, and a workstation without a network
  When the operator runs `autark8s check --only topology-schema`
  Then it passes, and nothing was fetched
```

**Gives an adopter:** the topology checked while they edit, also on a train.

```text
Scenario: a release that can't be reached holds up only the checks that read it
  Given a cluster whose release is not in the cache, and whose registry or GitHub can't be reached
  When the operator runs `autark8s check`
  Then every other check ends as PASS or FAIL
  And the eight that read the cluster's tree are NOT RUN, with the reason and the cluster
  And the command fails, and its summary names the failed and the not run apart
```

**Gives an adopter:** the faults in their own files, also during an outage, and no `PASS` from a check that saw nothing.

```text
Scenario: a fault in the project is still a fault
  Given a cluster with one of these:
    | its release has no valid signature |
    | one of its folders does not build |
  When the operator runs `autark8s check`
  Then kustomize is FAIL and says what is wrong
  And a check that could not look for it says NOT RUN, and no longer PASS
```

**Gives an adopter:** a fault is never mistaken for an outage, and one broken folder does not make other checks look green.

```text
Scenario: a long run says what it waits for
  Given one check that is quick and one that takes long
  When the operator runs both
  Then the quick one's line is printed at once
  And after 10 s without a line, the one still running is named on stderr
```

**Gives an adopter:** a slow run can be told from one that hangs.

```text
Scenario: Ctrl-C keeps what was found
  Given one check that failed and one that still runs
  When the operator presses Ctrl-C
  Then the findings of the first are printed, the second has no result, and the command ends as interrupted
```

**Gives an adopter:** no need to run it all again for a fault already found.

```text
Scenario: an adopter's own check keeps working
  Given a script of the adopter's that builds a cluster's folder, written for an earlier release
  When the operator runs `autark8s check --checks <its folder>`
  Then it gives the same result as before, and is NOT RUN when it would have passed without the tree
```

**Gives an adopter:** nothing to rewrite.

## Not covered

- Time limits and retries of a download, and `NOT RUN` for schemas, modules and providers: iteration 3.
- The limit on checks at once: the builder's own test, since nobody sees it from outside.
- **Live:** the first two scenarios, once each on a throwaway project with the real command and no network.
