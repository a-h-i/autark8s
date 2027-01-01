# The remove verbs: scenarios

Status: written by the builder; the maintainer reads them with the pull request

Iteration 7 of [the plan](../design.md#7-to-10). In all of them the project has the providers "main", which serves its domain, and "other", and the cluster "demo" writes "dev.example.com" at "main".

```text
Scenario: the last zone a cluster has at a provider
  Given "demo" also writes "apps.example.org" at "other", and has its writer there and states its identity
  When the adopter removes "apps.example.org" from "demo" at a terminal
  Then before the question they see the app zone, the identity and the files of that external-dns go, that the writer's file and the project's zone stay,
    what stays at "other", and `autark8s cluster dns writer remove demo other`, and nothing is written yet,
    and after a yes "demo" has lost all of it, keeps the writer's file, and has no file left to sync
```

**For the adopter:** they stop a cluster writing a zone without leaving it in a state that sync refuses, and know what is left to clean up.

```text
Scenario: one of two zones at a provider, from a script
  Given "demo" also writes "apps.example.org" and "www.example.org" at "other", with its writer
  When a script removes "apps.example.org" with `--apply`
  Then no question was asked, and "demo" keeps "www.example.org", its writer and its identity at "other"
```

**For the adopter:** an agent or a pipeline can drop a zone in one run, and the other zones carry on.

```text
Scenario: a writer the cluster still writes a zone with
  Given "demo" has a writer for "main" and states its identity
  When the adopter removes that writer at a terminal
  Then before the question they see that external-dns and the certificates stop for each zone the cluster writes at "main", by name,
    and that the credentials and the grants at "main" stay, and nothing is written yet,
    and after a yes the identity, the writer's file, its entry in `kustomization.yaml` and that external-dns are gone, and the app zones stay
```

**For the adopter:** they can take a credential out of a cluster, and see which names stop being updated before it happens.

```text
Scenario: the writer a removed zone left behind
  Given "demo" has a writer file for "other", and writes no zone there
  When the adopter removes that writer with `--apply`
  Then the file and its entry in `kustomization.yaml` are gone, and nothing was asked
```

**For the adopter:** the second step after removing a zone needs no edit by hand.

```text
Scenario: a zone nothing uses
  Given the project states "apps.example.org" at "other", and nothing names it
  When the adopter removes it from the project at a terminal
  Then before the question they see it go from `autark8s.yaml`, and that the zone, its records and grants stay at "other",
    and after a yes only that entry is gone
```

**For the adopter:** the project no longer lists a zone they gave up, and they know autark8s deleted nothing at the provider.

```text
Scenario: a zone something uses
  Given "dev.example.com" is named by "demo", "example.com" is its parent, and the domain is delegated from "example.org"
  When the adopter removes any of the three from the project with `--apply`
  Then the command refuses, names who uses it and the command that frees it, and the project is as it was
```

**For the adopter:** they can't break a cluster or a delegation by removing a zone, and learn what to do first.

## Not covered here

- **What the code it calls decides, which has tests:** what `cluster sync` writes for a cluster without a writer, and that it refuses a listed writer file that is gone.
- **What the builder's tests cover:** a dry run, a zone or a writer that is not there, an unknown provider, and the `external-dns` namespace of a cluster left with a writer file and no provider.
- **What stays at a provider:** no command reaches one to delete.
