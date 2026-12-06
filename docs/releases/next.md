## Added

- `infra:openbao`: OpenBao as an optional secret store, three replicas on Raft, unsealed through a KMS that speaks KMIP, set up on first start with a path per namespace for external-secrets, admin sign-in through the operators' OpenID Connect provider, daily snapshots to an object store, and its alerts. [restore-openbao.md](../procedures/restore-openbao.md) restores a snapshot.
- `operator-oidc-vars` gains `OPENBAO_OIDC_CLIENT_ID`, and the `infra-controllers` layer substitutes `operator-oidc-vars` when it exists.

## Fixed

- `autark8s init --tools <release>` pins the tools archive as well as the CLI: it pinned only the CLI, so the scripts and checks were not installed.
- Image automation updates the files under `kubernetes/<cluster>/apps`: it looked in `kubernetes/apps/<cluster>`, a folder a project does not have.

## Changed

- The `alert-rules` check accepts any link as an alert's `runbook_url`, such as a wiki page. A link to a file in the project's repository must still name a file that exists.
