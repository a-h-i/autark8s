# Outline

Status: approved 2026-12-23

## What is wanted

1. **A runbook for moving a control plane** to another host, on a cluster with one control plane or with three.
2. **Disaster recovery for a control plane that partly or fully failed.** The reader starts at [a control plane has failed](../../../docs/troubleshooting/control-plane-failed.md) and reaches the steps for their case, including the case where the host itself no longer answers.

## Why

- An adopter runs their own servers: a lost control plane or a dead server is theirs to recover, and these pages are all they have at that moment.
- One wrong command in these pages can bootstrap an empty etcd over a cluster's state, or wipe a member that held good data.
- A retirement on a real cluster ([#184](https://github.com/a-h-i/autark8s/issues/184)) had no page for either job.

## The reader

An adopter's operator: at ease with Linux and `kubectl`, not a contributor, possibly at night with the API down. In the first screen of a page they learn whether it is their page, what not to do, what they will lose and how long it takes. What a test ran is not their concern, except a limit that changes what they do.

## How we will know

- **Proven:** every command of a page is run as written by a stage of the dev platform's tests, every "Expected" is judged, and each judgement has been seen failing.
- **Fit for the reader:** an agent given only the published pages and a broken cluster on the dev platform recovers it, for each case, and its hesitations are fixed or answered.
- **Honest:** a case that was not run says so where the reader chooses their page, in a line.

## Limits

- The dev platform only. A move or a recovery on an adopter's cluster is theirs.
- A snapshot holds the cluster's Secrets: a stage keeps it in the run's own folder and removes it with the run.
- No new `prevent_destroy`, and none removed.
- A recovery page never asks an agent to decrypt a secret.

## Release

Not part of v0.2.0, and it does not wait for v0.3.0: pages and tests go out with patch releases, which update the site's documentation. A change to what `cluster sync` or another command does is judged for the release rule when it is built.

## Not in this plan

- One command that performs a move or a recovery. It becomes an issue when this plan closes, with what the iterations taught.
- The rest of [#184](https://github.com/a-h-i/autark8s/issues/184): retiring a host, the wipe, the provider's cancellation ([#379](https://github.com/a-h-i/autark8s/issues/379)).
- A cluster with two control planes, or more than three.
