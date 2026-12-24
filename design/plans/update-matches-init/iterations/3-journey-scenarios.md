# Iteration 3: the adopter's journey, scenarios

Status: approved 2026-12-23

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

Scenario: A release's manual steps are found
  Given a folder named for a version, with numbered scripts in it
  When the journey passes that version
  Then it runs them in order, and no list names them

Scenario: A manual step is forgotten
  Given a release that asks the adopter to change a file a new project also has
  And no script that does it
  When the journey runs
  Then the arrival at that release reports the file
  And the journey fails if the difference is still there at main

Scenario: A script fails
  Given a script that ends with an error
  When the journey runs it
  Then the journey fails and names the script

Scenario: The older project can't be made
  Given no network and nothing cached
  When the journey runs
  Then it fails and says that the older project could not be made
```

## Choices made with the scenarios

1. **A project on github.com gets GitHub's host keys in `repo.known_hosts`,** as a new one does.
2. **The journey is a step of CI's `check`,** which `gate` requires, and a command to run by hand (maintainer, 2026-12-24). It is not in the pre-push hook: it takes over two minutes and 5.5 GB of tools.
3. **A starter app's version in a project's own files counts as the adopter's,** so an older one is not a difference.

## Not covered

- Anything on a live cluster, a host or at a DNS provider.
- Projects not on github.com, registry mirrors, and starts other than the oldest version.
- The report on the latest release blocks nothing: that version is frozen.
