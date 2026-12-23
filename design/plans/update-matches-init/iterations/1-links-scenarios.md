# Iteration 1: links, scenarios

Status: draft

```text
Scenario: A new project's host alerts link to the website
  Given a new project whose cluster runs LGTM
  When someone opens the runbook link of any host alert
  Then a troubleshooting page of autark8s.org opens

Scenario: An existing project gets the new links
  Given a project made at v0.1 or v0.2, with its host alerts unedited
  When it is updated to the next minor
  Then its host alert files are the ones a new project gets

Scenario: An adopter's own changes are kept
  Given a project whose adopter changed a threshold beside a link and added an alert
  When it is updated to the next minor
  Then the threshold and the alert are as the adopter wrote them
  And the platform's alerts link to the website
  And the update does not stop

Scenario: An adopter's own link is kept
  Given a project whose adopter pointed a host alert at their own page
  When it is updated to the next minor
  Then that alert still links to their page

Scenario: The reference project passes its alert check
  Given the reference project
  When its alert rules are checked
  Then every rule passes
```

## Not shown by a test

- **The update from a released CLI:** `update` refuses a version GitHub does not list. It runs on the first candidate.
