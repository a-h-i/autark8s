# `cluster dns add`: scenarios

Status: written by the builder; the maintainer reads them with the pull request

Iteration 6 of [the plan](../design.md#6-cluster-dns-add). In all of them the project has the provider "main", whose driver can make zones and grant writers, and the cluster "demo".

```text
Scenario: a zone neither the project nor the cluster has
  Given the project states neither "apps.example.net" nor "example.net", and "demo" has no writer for "main"
  When the adopter adds "apps.example.net" to "demo" at a terminal, gives its parent, the writer's identity and its credentials
  Then before the last question they see both zones, the app zone, the identity, the writer's file and the files of its external-dns, and nothing is written yet,
    and after a yes the project states the zones and "demo" has the app zone and its writer, with no file left to sync
```

**For the adopter:** they ask for a zone and get everything it needs, with no file edited by hand and no second command.

```text
Scenario: the same from a script
  Given a script that pipes the writer's credentials as one mapping
  When it adds the zone with `--parent`, `--writer`, `--credentials -` and `--apply`
  Then the same is written, and no question was asked
```

**For the adopter:** an agent or a pipeline can do it in one run.

```text
Scenario: a second zone for a cluster that has its writer
  Given "demo" has a writer for "main" and states its identity
  When the adopter adds another zone to "demo"
  Then nothing is asked about the writer, its file stays as it is, and the command says that it reuses it
```

**For the adopter:** a zone costs no second trip to the secret store.

```text
Scenario: a zone another cluster has
  Given "demo" names "dev.example.com", and the cluster "prod" has no writer for "main"
  When the adopter adds "dev.example.com" to "prod" with prod's own credentials, without `--provider` or `--parent`
  Then the project's zones are as they were, "prod" has the app zone and a writer of its own, and the command says that "demo" shares the zone
```

**For the adopter:** they don't repeat what the project states, and they see who else writes the zone.

```text
Scenario: a writer whose identity is not stated
  Given "demo" has a writer file for "main" and states no identity
  When the adopter adds a zone
  Then nothing is asked about the writer, and the command says that sync grants the zone to nobody until `--writer` states the identity
  When they run it again with `--writer`
  Then the identity is stated, and the credentials are the same
```

**For the adopter:** they are not asked again for what a role or a granted key does not need, and a run that stopped half way is finished by the same command, with `--writer` when it had set an identity, as its error says.

```text
Scenario: a provider the project does not have
  Given the project has no provider "gcp"
  When the adopter adds a zone to "demo" at "gcp"
  Then the command refuses before any question, names `autark8s dns provider add gcp`, and the project is as it was
```

**For the adopter:** they learn the command that comes first before they have typed a credential.

## Not covered here

- **What the code it calls decides, which has tests:** which credentials are taken and how, a parent that is not above its zone, a driver that can't make zones or grant writers, one zone name at two providers.
- **What the builder's tests cover:** several providers and no `--provider`, a zone the cluster has already, the dry run, and `--credentials` for a writer that is there.
- **Whether the provider accepts the credentials:** the command reaches no provider.
