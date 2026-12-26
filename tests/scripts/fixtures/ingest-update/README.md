# A v0.2 project, and its update

What `mise-tasks/tests/manage-projects/ingest-update-acceptance` runs `autark8s update` on.

- **`project/`** is a project as the CLI of v0.2.3 makes it: `init`, a host, and the clusters `observability`, `obs` and `ci`, each with `infra:alloy:write-remote` and its credential. The starter's dashboards, its `AGENTS.md` and the settings of its editor and formatter are left out, as are its empty folders. It stays as v0.2.3 wrote it, whatever the CLI writes now. The keys and secrets are throwaway values, and nobody has the key that decrypts them. The platform's digests are the ones `update/` answers with.
- **`metrics-drop/`** is a cluster's own metrics filter, which one test adds.
- **`update/`** is a Go program that runs this checkout's update with releases it answers for itself, since `autark8s update` asks GitHub and verifies signatures. The test builds it inside the CLI's module, with `go build -overlay`, as it needs the packages of `cli/internal/`.
