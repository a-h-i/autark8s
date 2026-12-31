# The notices of `cluster sync`: scenarios

Iteration 9b of [the plan](../design.md#iterations). In both of them the project has the provider "main", which serves its domain, and "ci" is a cluster.

```text
Scenario: a cluster that needs a writer and has none
  Given "ci" has no writer for "main"
  When the adopter runs `autark8s cluster sync ci`
  Then sync names `autark8s cluster dns writer add ci main`
```

**For the adopter:** the command to type is in front of them, instead of the name of a file to make.

```text
Scenario: a writer with no identity stated
  Given "ci" has its writer for "main", whose driver can grant a writer its zones, and dns.writers.main is unset
  When the adopter runs `autark8s cluster sync ci`
  Then one `info:` line names `autark8s cluster dns writer add ci main --writer <principal>`, and says to leave it unset if the writer already has its rights
    and with the identity stated, or with a driver that can't grant, there is no such line
```

**For the adopter:** they learn that sync could grant the zones itself, and that a writer with rights of its own needs nothing.
