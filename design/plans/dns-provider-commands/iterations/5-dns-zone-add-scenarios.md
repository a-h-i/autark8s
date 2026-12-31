# `dns zone add`, and `dns infra set --parent`: scenarios

Status: written by the builder; the maintainer reads them with the pull request

Iteration 5 of [the plan](../design.md#5-dns-zone-add-and-dns-infra-set---parent). In all of them the project has the provider "main", whose driver can make zones, unless one says otherwise.

```text
Scenario: a zone below a parent the project lacks
  Given the project states neither "apps.example.com" nor "example.com"
  When the adopter adds "apps.example.com" at "main" with the parent "example.com", and confirms
  Then both zones are shown before the question and stated after it, the parent at "main",
    and the command says that the parent is taken to exist there
```

**For the adopter:** the zone and what it needs are one command, and they see that a second entry comes with it.

```text
Scenario: the project's only provider
  Given "main" is the only provider
  When a script adds a zone without `--provider`, with `--apply`
  Then the zone is stated at "main", and the output says that "main" was used
```

**For the adopter:** they don't repeat the one answer there is, and they see which it was.

```text
Scenario: a provider the project does not have
  Given the project has no provider "gcp"
  When the adopter adds a zone at "gcp"
  Then the command refuses, names `autark8s dns provider add gcp`, and the project is as it was
```

**For the adopter:** a typo or a missing step shows now, with the command that comes first.

```text
Scenario: a zone that is stated otherwise
  Given the project states "apps.example.com" at "main", and also has the provider "other"
  When the adopter adds "apps.example.com" at "other"
  Then the command refuses, names what is stated, and the project is as it was
```

**For the adopter:** a command that says "add" never moves a zone that clusters write.

```text
Scenario: a parent for a provider that can't make zones
  Given the driver of "main" can't make zones
  When the adopter adds a zone with a parent, or gives the domain one
  Then the command refuses, says to make the zone there and leave out `--parent`, and the project is as it was
```

**For the adopter:** they learn that the zone is theirs to make when they type, not at the next sync.

```text
Scenario: a parent for the domain
  Given the project's domain is "infra.example.com" at "main", and it does not state "example.com"
  When the adopter sets the domain's parent to "example.com" and confirms
  Then "example.com" is stated as a zone at "main" and as the domain's parent, and the domain gets no zone entry
```

**For the adopter:** sync can make their domain's zone, with no file edited by hand.

## Not covered here

- **What exists and has tests:** the question before a write, the dry run, a parent that is not above its zone, and what `dns infra set` refuses already.
- **What the builder's tests cover:** several providers and no `--provider`, no provider at all, and a zone that is stated already.
