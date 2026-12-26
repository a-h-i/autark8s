Status: draft

# The v0.2 quickstart works as written: scenarios

"The reader" runs the page's commands in order and does only what the page or a page it links tells them to do. The page is judged with the CLI of the release it ships in, whose `cluster add` pins the platform's release by digest.

## The first cluster

```text
Scenario: one server becomes a synced cluster
  Given one server with enough memory, and an empty folder
  When the reader follows the page from the first command to the last
  Then the cluster has one control plane and one worker, both Ready
  And every Flux layer is Ready
```

```text
Scenario: two servers become a synced cluster
  Given two servers joined by the provider's private network
  When the reader follows the page, with what it says to do differently for more than one server
  Then the control plane runs on one server and the worker on the other, both Ready
  And every Flux layer is Ready
```

```text
Scenario: nothing receives telemetry yet
  Given a project with no observability cluster
  When the reader finishes the page
  Then Alloy runs on the servers and on both nodes without restarting
  And its failed sends keep no Flux layer from being Ready
```

## What stops a reader early

```text
Scenario: a server with too little memory is found before any VM is made
  Given a 16 GiB server, under the minimum the page states
  When the reader has written the cluster's file with both nodes, and runs the project's checks
  Then the capacity check fails and says how many MiB are missing
  And no VM has been made
```

```text
Scenario: the reader skips Alloy's writer
  Given a reader who did every step but the one that adds the writer
  When they run the project's checks, where the page says to
  Then the Alloy check fails, before the cluster is made
```

```text
Scenario: the reader skips the worker
  Given a reader who did every step but the one that adds the worker
  When they bootstrap the cluster
  Then the bootstrap stops with an error after about 10 minutes
  And the runbook for creating a cluster names the missing worker as the cause, and the way back: add it, sync the cluster, bootstrap again
  And the second bootstrap succeeds
```

## How each is run

No automated test covers these; iteration 3 adds one. Each but the last is run by hand, and the commands and their output go under `Proven live:` in the pull request.

| Scenario          | Run                                                                                                                                                    |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| One server        | The dev platform, one 32 GiB server                                                                                                                    |
| Two servers       | The dev platform, two 16 GiB servers joined by a vSwitch; the worker's has `reserve_mib` at 6144, as the default 8192 does not fit beside the worker   |
| No telemetry      | Looked at in both runs: the layers, Alloy's pods and their restarts, and Alloy's service on each server                                                |
| Too little memory | A throwaway project and `autark8s check`; the server's memory is typed in, and the check runs before `cluster sync` makes a VM, so no server is needed |
| Writer skipped    | A throwaway project and `autark8s check`; no server is needed                                                                                          |
| Worker skipped    | Not run live: the page is read against the bootstrap's code, which waits 10 minutes for the Flux Operator                                              |

What stands in for the real thing:

- **The release:** the platform built from the branch, in a local registry and pinned by digest. Flux checks no release signature there.
- **The servers:** virtual ones, started from a Debian cloud image in place of the provider's rescue system.
- **The accounts:** the dev platform's DNS, Git, S3 and sign-in services, in place of the reader's providers. Their addresses and credentials differ from the page's examples.
- **Every other departure from the page is a finding.** The run lists each one.

## What only a person can judge

- **Whether the page is clear to someone new to autark8s:** the maintainer reads it once from top to bottom.
- **Whether adopters' first clusters sync:** seen after v0.2, from the issues they open.

## Not shown

- **The signed release:** only a candidate cut after both pull requests merge shows the page with the published, signed platform.
- **The bootstrap without a worker, and the way back from it:** neither has been run live. The wait and its limit are read from the code.

## Not covered

- **A server of exactly the minimum memory, running:** the dev platform has 16 and 32 GiB and nothing between. Only the capacity check's arithmetic shows it.
- **Real hardware and a provider's own steps:** the rescue system, the private network's order form, public DNS and GitHub.
- **Three servers or more, and three control planes:** two servers already show what changes.
- **A cluster that syncs without the added steps, or a check for a missing worker:** both change the CLI, in iteration 2 or later.
- **Building the observability cluster:** it has [its own page](../../../../docs/capabilities/observability.md).
