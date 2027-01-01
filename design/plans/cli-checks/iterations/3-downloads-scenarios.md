# Iteration 3: the downloads, scenarios

Status: approved 2027-01-01, with the three proposals below

```text
Scenario: a release that does not arrive holds up only the checks that read it
  Given a project whose platform release is not cached
  And one of the servers it comes from accepts the connection and then says nothing:
    | GitHub's API | the registry | Sigstore, which cosign asks for its trusted keys |
  When the operator runs `autark8s check`
  Then the other checks end as they do on any day
  And within the limit of that download the checks that read the release are NOT RUN, with what did not arrive and what to do
```

**Gives an adopter:** a dead server costs minutes at most, and never the results that did not need it.

```text
Scenario: a short fault at GitHub goes unnoticed
  Given GitHub's API answers 503 once and then answers as usual
  When the operator runs `autark8s check`
  Then it ends as if nothing had happened
```

**Gives an adopter:** no red CI run that only has to be started again.

```text
Scenario: schemas, modules or providers that do not arrive are not a fault of the project
  Given a project without faults, with empty caches
  And the server of its schemas, its OpenTofu modules or its providers refuses the connection, or stops sending
  When the operator runs `autark8s check`
  Then the check that needs them is NOT RUN, and says what did not arrive, from where, and to check the network or try again
  And a server that stopped sending is given up on after 60 seconds in which nothing arrived
```

**Gives an adopter:** they look at the network, and not for a mistake in their files.

```text
Scenario: a slow download that keeps moving is left to finish
  Given a provider that takes longer than 60 seconds to arrive, and never pauses that long
  When the operator runs `autark8s check`
  Then `tofu-validate` passes
```

**Gives an adopter:** a slow line still works.

```text
Scenario: a fault in the project stays a FAIL
  Given a project with one of these faults, and a working network:
    | a manifest of a kind that has no schema |
    | a cluster's module pinned to a digest that does not exist |
    | a cluster's OpenTofu root without its lock file |
  When the operator runs `autark8s check`
  Then the check fails at the first attempt, in the tool's own words
```

**Gives an adopter:** a real mistake is never explained away as the network.

```text
Scenario: Ctrl-C ends the command also when a tool does not listen
  Given `cosign` or `flux` is fetching the release and ignores the request to stop
  When the operator presses Ctrl-C
  Then the command ends within a few seconds, and leaves no tool running
```

**Gives an adopter:** no second terminal to find and kill a process.

## Where the plan does not fit

Each needs a yes or a no. What is proposed is not in [design.md](../design.md) yet.

1. **`cosign --timeout` does not cover Sigstore.** With that server silent, `cosign` 3.1.7 was still running after 40 s with `--timeout 10s`, and after 18 s with `--timeout 5s`, with a cached trust root as well as without. With a silent registry it ended in time.
   - **Proposed:** `--timeout 1m` stays, and the CLI stops a `cosign` that still runs a few seconds later, as an outage.
   - **The minute is no longer a guess:** a verification fetched 63 KB in 3 s, so a line of about 1 KB/s is enough.
2. **The limits add up, and the plan does not say so.** Each is for one download, and a run makes them one after another. With the three clusters of `examples/reference` and a silent server, `kustomize` could wait 60 s for each of up to 32 runs of `kubeconform`, about half an hour, and `tofu-validate` 3 attempts of 60 s for each of 3 clusters, 9 minutes.
   - **Proposed:** a check that gave up on a download starts no further one, and clusters that take their release from the same address share the answer. The longest waits are then about 1 minute for schemas, 3 for modules and 4 for the release.
   - **Costs:** a fault that only a later download would have shown is found on the next run. The run fails either way.
3. **The function that runs `cosign` and `flux` also runs `helm`, `kubectl` and `sops`** (`Output` in `cli/internal/tool/tool.go`). A SIGKILL could leave a `helm` upgrade half recorded.
   - **Proposed:** only `cosign` and `flux` are killed, 5 s after the SIGTERM, which is what the runner gives a check.

The rest fits the merged runner. A script says `NOT RUN` through the record it has: `lib.sh` writes the download there, and the check passes. So an adopter's own check that calls `kubeconform_manifests` becomes `NOT RUN` too when a schema does not arrive, where it is a `FAIL` today.

## Not covered

- **Held by unit tests:** the waits between attempts, `Retry-After`, which answers are tried again, and when "nothing arrived" is true.
- **The help and the docs:** the reviewer reads that they name the hosts, what is cached, that modules are not, and which checks need no network.
- **Other commands:** `update`, `repo host-keys` and the bootstrap of a cluster use the same downloads and gain the same limits. No scenario shows it.
- **Live:** the real command on a throwaway copy of `examples/reference`, with empty caches, through a local proxy that refuses, goes silent for one host or slows down. This way of cutting off a host was tried with `cosign`, which takes the proxy from `HTTPS_PROXY`.
- **Protection:** the builder writes the tests and nothing stops it from changing them, so the reviewer compares them with this text.
