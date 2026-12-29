# Iteration 5, the builder's plan

Working file. It goes in the last commit before the merge. The scenarios are in [5-tenants-scenarios.md](5-tenants-scenarios.md).

## Files

- `cli/internal/entail/tenants.go`: who the tenants are, and the derived folder `apps/lgtm/generated/`: a Kustomize component with a file per tenant and Grafana's patch. A new kind of file is one more entry of `derivedFiles`. It also refuses a project that lists its tenants by hand.
- `cli/internal/entail/alloy.go`, `passwords.go`: the ingest's cluster runs no Alloy before LGTM. Adding LGTM plans the whole cluster.
- `cli/autark8s/cmd/report/tenants.go`: what a person is told.
- `cli/internal/update/tenant_lists.go`: the v0.3.0 step.
- The LGTM starter without its lists; `examples/reference` and `fixture-projects/forgejo` moved.

## Steps

1. The derivation, the commands and the starter: `tenants_acceptance_test.go`.
2. The update step: `tenants-update-acceptance`, `ingest-update-acceptance`, the update journey.
3. The example projects, the pages and the release note.
4. The `full` stage's new steps, then the live run.

## What could bite

- `cluster signal` plans from an edited topology that is not on disk yet.
- Adding LGTM has to plan as if LGTM were there, or an addition to Alloy would refuse it.
- A patch of a person's own beside the derived folder wins over it, so a list left in another patch hides new tenants: the update looks for one.
- A file in `alertmanager/` that no list names becomes a tenant after the update.
- A Slack file that is there and not listed would be listed by the next sync.

## Choices this plan makes

- `grafana-patch.yaml` leaves the starter: it held only the lists.
- The update stops on a comment of a person's inside a list that goes, as it has no place to keep it.
