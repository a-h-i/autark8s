# Scenarios: Tempo in kind

Status: approved 2027-01-01

For [#2216](https://github.com/a-h-i/autark8s/issues/2216), with #2220. Tempo runs on a cluster made for the test, with the platform's manifests and network policies and a sample project's config, as Loki's test does. Each proof was tried once against Tempo 3.1.2 with the config our values render, in plain containers.

```gherkin
Scenario: A tenant's trace comes back to that tenant only
  Given Tempo is installed with a sample project's config, and healthy
  When the tenant ci sends a trace
  Then the tenant ci reads the same trace back
  And the tenant production does not find it

Scenario: Traces reach the project's object store
  Given the object store's certificate is signed by the project's own root
  When the tenant ci has sent a trace
  Then the project's bucket for Tempo has the tenant's traces

Scenario: The metrics made from traces go to Mimir, as the trace's own tenant
  When two tenants each send a trace
  Then Mimir's write address gets each service's metrics as its own tenant

Scenario: A tenant with its own period for traces loses nothing else
  Given the project states a period for the traces of the tenant production alone
  When production sends a trace
  Then production reads the same trace back
  And Mimir's write address gets the metrics made from it
```

The last one is there because Tempo drops all its defaults for a tenant that has one setting of its own. `apps/lgtm/retention` repeats them, with the numbers of the pinned version. Without the rates Tempo refuses every trace of that tenant, and without the processors it makes no metrics from them, while every pod is healthy.

## Shown once, by hand

```gherkin
Scenario: A missing repeated default fails the test
  Given the retention's template without the limits it repeats for Tempo
  When the test runs
  Then it fails at production's trace, and its output has Tempo's own reason
```

## Not covered

- Mimir taking what Tempo sends: a stand-in with Mimir's names and labels receives it, as in Loki's test.
- The path through the gateway and from Alloy: #2230, #2222 and #2223.
- Deleting traces after their period: the shortest is a day.
- A service graph between two services: the metrics of one service show that the generator runs and where it writes.
