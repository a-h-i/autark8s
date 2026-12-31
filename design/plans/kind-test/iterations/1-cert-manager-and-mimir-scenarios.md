# Scenarios: cert-manager and Mimir in kind

Status: approved 2026-12-31

For [#2216](https://github.com/a-h-i/autark8s/issues/2216), with #2217 and #2218. "The test" is one run for one component, on a cluster made for it, with the platform's manifests, its Cilium settings and its network policies, and a sample project's config.

## cert-manager

```gherkin
Scenario: A Gateway that asks for a certificate gets one
  Given cert-manager is installed and healthy
  And a Gateway names a hostname and an issuer
  When cert-manager sees the Gateway
  Then the Secret the Gateway names holds a certificate for that hostname
```

## Mimir

```gherkin
Scenario: What a tenant writes comes back to that tenant only
  Given Mimir is installed with a sample project's config, and healthy
  When the tenant ci writes a sample
  Then the tenant ci reads the same value back
  And the tenant production finds nothing

Scenario: Each tenant's alert reaches where its config sends it
  Given Mimir runs with the config our starter writes for each tenant
  When a rule of a tenant fires
  Then the receiver gets the alert at that tenant's own address
```

## The test itself

```gherkin
Scenario: A change runs only the components it can affect
  Given both components passed before
  When a change touches Mimir's version and nothing cert-manager reads
  Then Mimir's test runs, and cert-manager's earlier result is used

Scenario: A new component can't be forgotten
  Given a component's folder is added to the platform
  When it has no job to do in the test, and isn't named as left out
  Then the check fails and names the folder

Scenario: A failed run says what was wrong
  When a component isn't healthy in time, or its job isn't done
  Then the output names the component and the step, and has its pods' state and last log lines
  And the cluster and everything made for it are gone
```

## Shown once, by hand

It would double Mimir's time on every run, so it is run before the test merges and not kept.

```gherkin
Scenario: A config that Mimir refuses fails the test
  Given the Alertmanager config from before #183 was fixed
  When Mimir starts with it, and every pod is healthy
  Then the test fails, and its output has Mimir's own reason
```

## Not covered

- An upgrade from the last version with data in place: each run installs from nothing.
- An issuer that asks an outside certificate authority: `adi/bridge/live/run` does that, and #2229 takes it up.
- What kind forces: its own node image instead of Talos, and four of Cilium's settings: the API server's address and port, the network card's name, and how pods reach kind's DNS.
