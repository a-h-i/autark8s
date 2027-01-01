# The list commands: scenarios

Status: written by the builder; the maintainer reads them with the pull request

Iteration 8 of [the plan](../design.md#7-to-10). In all of them the project has the providers "main", which serves the domain, and "gcp", and the clusters "ci" and "prod". The commands only read: none of them changes a file, decrypts one or reaches a provider.

```text
Scenario: which providers the project has
  Given the driver of "main" is installed and the driver of "gcp" is not
  When the adopter runs `autark8s dns provider list`
  Then each provider shows its driver, whether it serves the domain, its credentials file and its number of zones,
    "main" shows what its driver can do, "gcp" shows `-` with a warning that says why, and the command succeeds
```

**For the adopter:** they see their DNS accounts on any checkout, without installing a tool or holding a key.

```text
Scenario: which zones the project has, and who uses them
  Given "ci" and "prod" name "apps.example.com", whose parent is "example.com"
  When the adopter runs `autark8s dns zone list`
  Then the domain and each zone show their provider, parent and users: the clusters, the domain and the zones below them
```

**For the adopter:** they know what would stop a zone from being removed before they try.

```text
Scenario: which zones a cluster writes
  When the adopter runs `autark8s cluster dns list ci`
  Then the cluster's own zone under the domain and each of its app zones show their role, provider, writer file and identity
```

**For the adopter:** they see which names a cluster publishes, and with whose credentials.

```text
Scenario: which writer a cluster still lacks
  Given "prod" has no writer file for "main"
  When the adopter runs `autark8s cluster dns writer list`
  Then each cluster shows, per provider, whether the writer file is there, the identity and the zones the cluster writes with it,
    and "prod" shows the `autark8s cluster dns writer add prod main` command that makes the missing one
```

**For the adopter:** they can finish a cluster's DNS by copying one command.

```text
Scenario: a cluster file is broken
  Given the file of one cluster says another name
  When the adopter runs one of the four commands without naming a cluster
  Then the rest is listed, then the broken cluster, and the command fails
```

**For the adopter:** a script never takes a partial answer for the whole one.

```text
Scenario: nothing is there yet
  Given a project, or a cluster, with none of what is asked for
  When the adopter runs one of the four commands
  Then one line says so and names the command that adds the first one
```

**For the adopter:** an empty answer tells them what to do next.
