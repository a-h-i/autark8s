# `dns infra set`: scenarios

Status: draft

Iteration 1 of [the plan](../design.md#1-dns-infra-set). Each scenario has what it settles for an adopter.

```text
Scenario: the domain of a new project
  Given a project as `autark8s init` made it, with no cluster
  When the adopter sets the zone to their domain and confirms
  Then the project states that domain, and a cluster added next gets its names under it
```

**For the adopter:** the first setting every project needs is a command, not an edit.

```text
Scenario: a provider for the domain that is already set
  Given a project with a domain, a provider "main" and a cluster "demo"
  When the adopter sets only the provider, to "main", and confirms
  Then the domain is as it was, "main" serves it, and the command says to sync "demo"
```

**For the adopter:** a provider that was added gets used, and they know what to run next.

```text
Scenario: a provider the project does not have
  Given a project whose only provider is "main"
  When the adopter sets the provider to "mian"
  Then the command refuses it, names "main", and the project is as it was
```

**For the adopter:** a typing mistake shows now, not at the next sync.

```text
Scenario: a domain that a cluster's API name is not under
  Given a cluster "demo" whose API name is k8s.demo.infra.example.com
  When the adopter sets the zone to example.org
  Then the command refuses it, names "demo" and its API name, and the project is as it was
```

**For the adopter:** they can't leave a running cluster with a project that no longer syncs.

**Not covered here,** because it exists and has tests: a domain that is not a zone's name, a provider with no domain, the question in a terminal and `--apply` without one, and an unknown field in `autark8s.yaml`.

**How they run:** as Go tests of the command on a project in a temporary folder. They need no driver, no key and no network. No live run: the command writes one file, and `cluster sync` reads the same setting as before.
