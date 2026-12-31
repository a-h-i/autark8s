# `dns provider add`: scenarios

Status: written by the builder; the maintainer reads them with the pull request

Iteration 4 of [the plan](../design.md#4-dns-provider-add). In all of them the project has a `mise.lock` and an admin's age key.

```text
Scenario: the first provider of a project, typed at the prompt
  Given a new project with no provider, whose driver "route53" is not pinned
  When the adopter adds "main" with that driver, answers what is asked for and confirms
  Then the driver's pin, the provider with its settings, its encrypted credentials and the domain are shown before the last question,
    the project is as it was until that question is answered, and after a yes it states all of them
```

**For the adopter:** a project gets its DNS with one command and no name to look up, and nothing is half done if they stop.

```text
Scenario: the first provider, from a script
  Given a new project with no provider
  When a script adds "main" with the settings, the domain and its parent as flags, the credentials on stdin and `--apply`
  Then the project states all of them, the parent as a zone too, no question was asked, and no credential is in the output or in a readable file
```

**For the adopter:** an agent or a script can do all that a person can, and leaves nothing to clean up.

```text
Scenario: a run that is not confirmed
  Given a new project with no provider
  When the adopter adds one without `--apply` in a script, or says no in a terminal
  Then the project is as it was, `mise.toml` and `mise.lock` too
```

**For the adopter:** they can try the command, credentials included, and it costs nothing.

```text
Scenario: a script that leaves out what the driver needs
  Given a driver that needs a setting and credentials
  When a script gives neither
  Then the command refuses, names the setting and what the credentials can be in one message, and the project is as it was
```

**For the adopter:** they correct the script once, not once for each missing value.

```text
Scenario: a second provider
  Given the project's domain is at "main"
  When the adopter adds the provider "other" and confirms
  Then "other" is stated, and the domain is the same and was not asked about
```

**For the adopter:** adding an account never moves the domain of a project that runs.

```text
Scenario: a provider that is there already
  Given "main" has an optional setting, and the cluster "demo" writes names there
  When the adopter adds "main" again without that setting, with new credentials, and confirms
  Then what is replaced and what is dropped is shown before the question, only the new values are in the project,
    and the command names `autark8s cluster sync demo`
```

**For the adopter:** credentials are rotated and settings corrected with the command they know, and they see what goes.

```text
Scenario: a credentials file that another provider uses
  Given the provider "main" keeps its credentials in "dns/other.sops.yaml"
  When the adopter adds the provider "other"
  Then the command refuses before it asks anything, names "main", and the project is as it was
```

**For the adopter:** adding one provider can't break another.

```text
Scenario: a driver of one's own
  Given a driver that autark8s does not publish, installed by the project's own pin
  When the adopter adds a provider with it and its image
  Then the provider is stated with the image, `mise.toml` is as it was, and the command names the file it ran;
    without the image, or without the driver, a script is refused and told what to give
```

**For the adopter:** their own driver gets the same command as the built-in ones.

## Not covered here

- **What exists and has tests:** how credentials are read, typed and refused, the question before a write, and what `dns infra set` refuses.
- **What the builder's tests cover:** a setting of the wrong type or with an unknown name, a file that changes while the command asks, a driver that can't make zones and a parent, and a driver that no longer fits a cluster.
- **Whether the provider accepts the credentials:** the command reaches no provider. `cluster sync` does.
