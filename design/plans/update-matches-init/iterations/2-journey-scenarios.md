# Iteration 2: the adopter's journey, scenarios

Status: draft

## The journey

```gherkin
Scenario: An adopter goes from the oldest supported version to main
  Given a project made by the released CLI of the oldest supported version
  And random files and edits of the adopter's
  When it is updated to the latest release, and then to a build of main, doing each release's manual steps
  Then each arrival lists every difference from a new project holding the same edits
  And the arrival at main has none

Scenario: The adopter's work survives
  Given edits beside lines that changed between the versions
  When an update stops on a conflict, and the adopter resolves it and continues
  Then every file and edit of the adopter's is in the project at both arrivals

Scenario: A failed run can be repeated
  Given a run that failed and printed its seed
  When it is run again with that seed
  Then it makes the same files, edits and conflicts
```

## What a contributor meets

```gherkin
Scenario: A starter file changes without an update step
  Given a new alert in a starter file
  When the journey runs
  Then it fails and names the file and the difference

Scenario: The step is added
  Given the same change and a step that brings it
  When the journey runs
  Then it passes, and no test was edited

Scenario: A version in a starter is raised
  Given a Renovate bump of an Ansible collection
  When the journey runs
  Then it passes without a step

Scenario: A release has manual steps and no script
  Given release notes that tell the adopter to change a file
  When no script beside them does it
  Then the journey fails and names the release

Scenario: The older project can't be made
  Given no network and nothing cached
  When the journey runs
  Then it fails and says that the older project could not be made
```

## What an adopter meets in `update`

```gherkin
Scenario: An older version is raised
  Given a project whose community.crypto is older than a new project's
  When it is updated
  Then it has the new project's version

Scenario: A newer version is kept
  Given an adopter who already moved to a newer version
  When the project is updated
  Then their version stays

Scenario: An image of the adopter's own is kept
  Given an adopter who takes yq from their own registry
  When the project is updated
  Then their image stays, and the update says that it left it
```

## Choices the design left open

1. **Forgejo's version is raised like the others.** Flux moves it only where image automation runs.
2. **A project on github.com gets GitHub's host keys in `repo.known_hosts`,** as a new one does.
3. **The journey is a CI job of its own that `gate` requires,** and a command to run by hand. It is not in the pre-push hook: it takes over two minutes and 5.5 GB of tools.

## Not covered

- Anything on a live cluster, a host or at a DNS provider.
- Projects not on github.com, registry mirrors, and starts other than the oldest version.
- The report on the latest release blocks nothing: that version is frozen.
