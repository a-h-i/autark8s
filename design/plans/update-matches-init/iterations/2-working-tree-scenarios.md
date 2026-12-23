# Iteration 2: working tree, scenarios

Status: draft

"Matches" means the same files with the same content, but for the exceptions below and for keys, certificates and secrets, which differ in any two projects.

```text
Scenario: A project from v0.2.0 matches a new one
  Given a project made by the released v0.2.0, with every component and no edits
  When it is updated to the version in progress
  Then it matches a project that version makes fresh

Scenario: A project from the oldest supported version matches a new one
  Given a project made by the released v0.1.0, with every component and no edits
  When it is updated to the version in progress
  Then it matches a project that version makes fresh

Scenario: A starter change that existing projects would miss is refused
  Given a change to a file a new project gets, and no step that brings it to existing projects
  When the tests run
  Then they fail, and name the file and the version the older project came from

Scenario: A starter change with its step passes
  Given the same change, with a step that brings it to existing projects
  When the tests run
  Then they pass, with no change to the tests

Scenario: An exception that is no longer needed is refused
  Given a listed exception for a file that matches
  When the tests run
  Then they fail, and name the exception

Scenario: A version the adopter chose is kept
  Given a project from v0.1.0 whose adopter moved community.crypto and the yq image to versions of their own
  When it is updated to v0.2.1
  Then both versions are the adopter's
```

## Exceptions

| What                                                               | Why `update` leaves it                                                          |
| ------------------------------------------------------------------ | ------------------------------------------------------------------------------- |
| `README.md`, `AGENTS.md`                                           | The adopter's own text                                                          |
| The Forgejo image's tag                                            | Flux's image automation moves it                                                |
| v0.1's external-dns and DNS-01 entries, and its DNS settings files | v0.2.0's notes leave them to the adopter, who moves them by hand before v0.3.0  |
| `dns.infra.zone`, `dns.acme_email`, `repo.known_hosts`             | Only the adopter knows the first two; `autark8s repo host-keys` writes the last |
| The files `autark8s cluster sync` writes                           | `update` does not run it, and v0.2.0's notes ask the adopter to                 |

## Repaired by v0.2.1's steps

In projects from v0.1, where the adopter has not changed them: `community.crypto`, the `yq` image, and the starter's comments and descriptions in `autark8s.yaml`, `mise.toml` and `outputs.tf`.

## To decide

1. **The older projects are stored in the repository,** one small archive per minor line, made once by the released CLI, without secrets. Building the old CLI in each run instead needs the network and GitHub: `cluster add` verifies its release there.
2. **A project starts from the first release of each supported minor.** Projects made by v0.1.0, v0.1.1 and v0.1.3 differ only in versions.
3. **A bump of a version in a starter comes with a step.** The alternative is to except every such version, and leave existing projects behind.
4. **The oldest version is in `cli/internal/update/oldest-supported`,** read by the test only. `autark8s update` goes on accepting older projects.

## Not shown by a test

- **The update from a released CLI:** it runs on v0.2.1's first candidate.
- **The released versions themselves:** iteration 3.
