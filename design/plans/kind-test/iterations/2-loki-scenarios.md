# Scenarios: Loki in kind

Status: approved 2027-01-01

For [#2216](https://github.com/a-h-i/autark8s/issues/2216), with #2219. Loki runs on a cluster made for the test, with the platform's manifests and network policies and a sample project's config, as Mimir's test does. Each proof was tried once against Loki 3.7.11 with the config our values render.

```gherkin
Scenario: What a tenant logs comes back to that tenant only
  Given Loki is installed with a sample project's config, and healthy
  When the tenant ci writes a log line
  Then the tenant ci reads the same line back
  And the tenant production finds nothing

Scenario: Logs reach the project's object store
  Given the object store's certificate is signed by the project's own root
  When Loki is told to write out what it holds
  Then the project's bucket for Loki has the tenant's logs

Scenario: A log rule's results go to Mimir, as the rule's own tenant
  Given two tenants each have a log rule that fires and one that records a value
  When Loki evaluates them
  Then Mimir's Alertmanager address gets each alert as its own tenant
  And Mimir's write address gets each value as its own tenant

Scenario: The numbers behind the stream-limit alert are there
  Given the tenant ci has written logs
  When Loki's metrics are read where the platform collects them
  Then they have ci's active streams
  And the limit those are measured against
```

The last one is an exception to the rule against tests of metrics (the maintainer, 2027-01-01): the limit is there only because our `-target` overrides the chart's, and without it `LokiTenantNearStreamLimit` goes silent.

## Shown once, by hand

```gherkin
Scenario: A Loki that can't trust the object store fails the test
  Given Loki's config without the project's root
  When the test runs
  Then it fails, and its output has Loki's own reason
```

## Not covered

- Mimir taking what Loki sends: a stand-in with Mimir's names and labels receives it. Running both would add Mimir's five minutes and 4 GiB.
- The path through the gateway and from Alloy: #2230, #2222 and #2223.
- Deleting logs after their period: the shortest is a day.
- `LokiTenantNearStreamLimit` firing: it needs 15 minutes, and its rule belongs to the project.
