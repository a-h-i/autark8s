# Findings

## Current release and project update paths

- Releases publish a CLI archive, tools, a host collection, a Kubernetes OCI artifact from `kubernetes/`, and an OpenTofu modules OCI artifact. There is no dashboard artifact. Source: [`docs/contributing/release-flow.md`](../../../docs/contributing/release-flow.md#1-what-a-release-publishes), [`scripts/publish-oci`](../../../scripts/publish-oci).
- `autark8s init` writes files embedded from `cli/internal/project/starter/`; starter files already present are kept. Source: [`cli/internal/project/starter.go`](../../../cli/internal/project/starter.go), [`cli/internal/project/init.go`](../../../cli/internal/project/init.go).
- `autark8s update` applies registered per-release steps after moving project pins. Existing steps can add a missing file (`AddFile`) or three-way merge release content into a project file (`Merge`); conflicts stop the update for manual resolution. Source: [`cli/internal/update/snapshot.go`](../../../cli/internal/update/snapshot.go), [`cli/internal/update/addfile.go`](../../../cli/internal/update/addfile.go), [`cli/internal/update/merge.go`](../../../cli/internal/update/merge.go).
- The current dashboards total about 88 KiB across six JSON files, including folder definitions. Source: `dashboards/` in this checkout, measured 2026-12-19.

## Grafana Git Sync

- The base enables only GitHub in `[provisioning] repository_types` and permits Grafana egress to `github.com` and `api.github.com`. Source: [`kubernetes/apps/lgtm/grafana/helmrelease.yaml`](../../../kubernetes/apps/lgtm/grafana/helmrelease.yaml), [`kubernetes/apps/lgtm/grafana/ciliumnetworkpolicy.yaml`](../../../kubernetes/apps/lgtm/grafana/ciliumnetworkpolicy.yaml).
- The repository's Grafana notes describe OSS 13.3.1. Grafana documents Pure Git support for any provider using Smart HTTP protocol v2, and says Pure Git lacks provider API features such as automated PR comments, webhook sync and source links. Source: [`design/research/grafana.md`](../../research/grafana.md#git-sync), [Grafana compatible providers](https://grafana.com/docs/grafana/latest/as-code/git-sync/usage-limits/), [Grafana setup](https://grafana.com/docs/grafana/latest/as-code/git-sync/git-sync-setup/).
- Grafana's docs list GitHub, GitHub Enterprise, GitLab, Bitbucket and Pure Git. GitLab and Bitbucket integrations are available in Enterprise/Cloud, while Pure Git works in OSS. Pure Git workflows rely on the adopter's Git host for review; they do not get provider-specific PR automation. Source: [Grafana compatible providers](https://grafana.com/docs/grafana/latest/as-code/git-sync/usage-limits/).
- The current adopter runbook connects Grafana to the platform repository's `main`; the observability design points to it. Source: [`docs/runbooks/connect-grafana-to-the-dashboards.md`](../../../docs/runbooks/connect-grafana-to-the-dashboards.md), [`design/observability/observability.md`](../../observability/observability.md).

## Documentation placement

- The docs guide defines Project pages as explanations of a project's folders and their files. The existing connection page is listed as a runbook, whose guide defines a repeating goal and its path. Source: [`docs/contributing/documentation-guide.md`](../../../docs/contributing/documentation-guide.md#2-the-websites-sections), [`docs/contributing/runbook-writing-guide.md`](../../../docs/contributing/runbook-writing-guide.md#1-a-runbook-has-a-goal), [`web-docs/nav.yaml`](../../../web-docs/nav.yaml).
- `web-docs/nav.yaml` supports a `was` route for preserving a page URL when it moves. Source: [`web-docs/README.md`](../../../web-docs/README.md#navyaml).
