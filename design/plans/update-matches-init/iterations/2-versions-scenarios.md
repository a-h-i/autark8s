# Iteration 2: `update` raises a starter's versions, scenarios

Status: approved 2026-12-23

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

Forgejo's version is raised within its major: Flux moves it only where image automation runs, and its policy allows one major.
