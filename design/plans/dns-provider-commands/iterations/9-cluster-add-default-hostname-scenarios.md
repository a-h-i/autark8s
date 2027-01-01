# `cluster add`: the API's name and what to do next: scenarios

Iteration 9 of [the plan](../design.md#iterations). In all of them the project's domain is `infra.example.com`.

```text
Scenario: the API's name is offered
  Given an adopter at a terminal who gives no API name
  When they add the cluster "ci"
  Then the command offers k8s.ci.infra.example.com before it writes anything, and an empty answer takes it
```

**For the adopter:** they need not know the rule that puts an API's name below the cluster's own zone.

```text
Scenario: a script leaves the API's name out
  Given a script with no terminal
  When it adds the cluster "ci" without `--api-hostname`
  Then "ci" is added with the API name k8s.ci.infra.example.com, and the command says that name
```

**For the adopter:** one value fewer to build in every script.

```text
Scenario: what to do next when a provider serves the domain
  Given the provider "main" serves the project's domain
  When the adopter adds the cluster "ci"
  Then the next steps name `autark8s cluster dns writer add ci main` for the cluster's own names, and `autark8s cluster dns add ci <zone>` for an app zone
```

**For the adopter:** the command to type is in front of them, instead of a failed or partial sync.

```text
Scenario: what to do next when no provider serves the domain
  Given no provider serves the project's domain
  When the adopter adds the cluster "ci"
  Then the next steps name `autark8s dns provider add <provider> --driver <driver> --set-infra`, or making by hand the API's record that `autark8s cluster sync ci` prints
```

**For the adopter:** they learn that the cluster's name needs a record, and the two ways to get it.
