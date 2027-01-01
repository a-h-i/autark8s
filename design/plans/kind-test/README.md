# A changed component is shown working in kind before it merges

Status: approved 2026-12-31. Progress is in [#2216](https://github.com/a-h-i/autark8s/issues/2216).

| File                                                                                                 | Holds                              |
| ---------------------------------------------------------------------------------------------------- | ---------------------------------- |
| [iterations/1-cert-manager-and-mimir-scenarios.md](iterations/1-cert-manager-and-mimir-scenarios.md) | What the first iteration must show |
| [iterations/2-loki-scenarios.md](iterations/2-loki-scenarios.md)                                     | What Loki's test must show         |

## How it works

- **One test task for each component,** with its own kind cluster of one node, its own list of sources and its own stored result. Two can run at once.
- **What every run shares is written once:** the cluster, Cilium with the platform's values and `configs/security`, Flux's source and helm controllers, applying a folder, waiting for a release, the report of a failure, and the cleanup.
- **Pods reserve next to nothing,** by a MutatingAdmissionPolicy the shared part adds to each cluster. Limits and every component's settings stay as shipped.
- **A component's own part says** which folders it needs and what its job is.
- **The manifests are not changed.** What an adopter supplies comes from `fixture-projects/forgejo`, with the platform's folder in place. Secrets are made for the run.
- **An outside service is a container beside the cluster,** reached by the name the sample project gives it: the object store (the dev platform's RustFS image) and the receiver of the alerts.
- **A fast check compares `kubernetes/` with the tasks and a list of what is left out,** each with its reason or its issue.
- **In CI** one job runs every task, on pull requests, and `gate` waits for it. Up to three run side by side, then each task tagged `alone` by itself. A failed one doesn't stop the others. A change that touches nothing they read replays the stored results. The pre-push hook and `mise run test` leave them out.

## Decided

- **One cluster for each component.** A shared one saves a minute or two of set-up, but ties the components' stored results together and blurs which one failed.
- **Reservations are lowered, not the manifests.** Mimir's pods reserve about 16 GiB and use far less.
- **One CI job for all the tests,** not one for each component.
- **Four of Cilium's settings differ,** because kind forces them: `k8sServiceHost`, `k8sServicePort`, `devices` and `bpf.hostLegacyRouting`.

## Iterations

1. cert-manager and Mimir. Then look at the time in CI and at flakiness before a third.
2. The other components, one issue each.
