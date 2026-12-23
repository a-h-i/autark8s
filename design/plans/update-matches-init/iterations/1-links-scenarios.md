# Iteration 1: links, scenarios

Status: approved 2026-12-23

```text
Scenario: A new project's host alerts link to the website
  Given a new project whose cluster runs LGTM
  When someone opens any runbook link of the host alerts
  Then a troubleshooting page of autark8s.org opens

Scenario: An existing project gets the new links
  Given a project made at v0.1 or v0.2.0, with its host alerts unedited
  When it is updated to v0.2.1
  Then its host alert files are the ones a new project gets

Scenario: An adopter's own changes are kept
  Given a project made at v0.2.0, whose adopter changed a threshold beside a link and added an alert
  When it is updated to v0.2.1
  Then the threshold and the alert are as the adopter wrote them
  And the platform's alerts link to the website
  And the update does not stop

Scenario: An adopter's own link is kept
  Given a project made at v0.2.0, whose adopter pointed a host alert at their own page
  When it is updated to v0.2.1
  Then that alert still links to their page

Scenario: The reference project passes its alert check
  Given the reference project
  When its alert rules are checked
  Then every rule passes
```

## Not shown by a test

- **The update from a released CLI:** it refuses a version GitHub does not list, so it runs on v0.2.1's first candidate. The tests give the update its list of releases, and start from v0.1 and from v0.2.0.
- **An edited project from v0.1** passes through v0.2.0's own merge first, which can stop on an edit beside the alert it adds. That snapshot is frozen.
