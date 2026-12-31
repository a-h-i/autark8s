# `cluster dns writer add`: scenarios

Status: approved 2026-12-31

Iteration 3 of [the plan](../design.md#3-cluster-dns-writer-add). In all of them the project has the provider "main", and the cluster "demo" writes names there.

```text
Scenario: a writer typed at the prompt
  Given "demo" has no writer for "main", whose driver takes an access key or a role
  When the adopter adds one, gives its identity, picks the access key, types what is asked for and confirms
  Then "demo" has the credentials, encrypted, and the files of its DNS writer, nothing secret was shown,
    and the next sync grants that identity the zones of "demo"
```

**For the adopter:** a cluster gets its writer with nothing to look up, and is asked only for what their way of signing in needs.

```text
Scenario: credentials piped from a secret tool
  Given a script that pipes the writer's credentials as one mapping
  When it adds the writer with `--credentials -` and `--apply`
  Then "demo" has its writer, no question was asked, and no credential is in the output or in a readable file
```

**For the adopter:** a script or an agent can do it, and leaves nothing to clean up.

```text
Scenario: credentials from a file
  Given a file of the adopter's own that holds the credentials
  When they add the writer with that file and confirm
  Then "demo" has its writer, and the command warns to delete the file, which is still there
```

**For the adopter:** nothing is retyped, and they know that a readable copy is left.

```text
Scenario: a name the driver does not take
  Given a credentials file with one name misspelt
  When the adopter adds the writer with it
  Then the command refuses, lists the names the driver takes, shows nothing the file holds, and the project is as it was
```

**For the adopter:** the mistake shows now and not in the cluster, and the message is safe to paste into an issue.

```text
Scenario: a writer that is there already
  Given "demo" has a writer file for "main" that was made by hand, and an identity
  When the adopter adds the writer again with new credentials only
  Then the command names the file it replaces before it asks, and after a yes the file holds only the new credentials
    and the identity is the same
```

**For the adopter:** a credential is rotated with the same command, and they see what goes before it does.

```text
Scenario: an identity for a writer that has its credentials
  Given "demo" has a writer file for "main" and states no identity
  When the adopter gives the identity only
  Then the identity is stated, the credentials are the same and were not asked for, and the next sync grants it the zones
```

**For the adopter:** they can follow the advice of sync without replacing credentials that work.

```text
Scenario: the project's own credentials for a cluster
  Given an admin who can decrypt the project's credentials for "main"
  When they add the writer with `--same-credentials` and confirm
  Then "demo" has those credentials, none was asked for or shown, and the command says that it copied values only,
    not a file that one of them names
```

**For the adopter:** a trial needs one credential, and it is used twice only when they ask for that.

```text
Scenario: a provider the cluster writes no zone at
  Given the project also has the provider "other", which does not serve its domain, and "demo" writes no zone there
  When the adopter adds a writer for "other" to "demo"
  Then the command refuses before it asks for a credential, names `cluster dns add demo <zone>`, and the project is as it was
```

**For the adopter:** they learn that the zone comes first, and no unused credential is left in the project.

```text
Scenario: a driver too old to say what it takes
  Given the project pins a driver released before drivers could describe themselves
  When the adopter adds the writer
  Then the command refuses before it asks for a credential, names the driver and its version, and says how to move to one that can
```

**For the adopter:** a project that pinned its driver before v0.3.0 meets this, and the message is the way out.

## Not covered here

- **What exists and has tests:** an unknown cluster or provider, a driver that is not installed, the question before a write, the dry run, an identity for a driver that can't grant.
- **What the builder's tests cover:** [the proof on credentials](../design.md#proof), a file with part of a credential or of two types.
- **Whether the provider accepts the credentials:** the command reaches no provider. A wrong value shows in the cluster, as today.
