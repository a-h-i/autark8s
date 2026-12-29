# Build shipped apps with the cluster issuer

1. Scenarios 1–4. Validate default_issuer in topology and schema. Resolve the explicit default before a sole listed issuer in entail. Test malformed names, empty and multiple lists, and refusal in dns-vars without changing the legacy gate. Refresh cluster-vars fixtures.
2. Scenarios 1–5. Substitute in the three apps and check rendered layers per cluster. Test overrides, stale generated names, waiting and custom issuers, external groups, absent topology and settings collisions. Check all top-level settings vars because Flux can override cluster-vars.
3. Scenario 6. Preserve the old issuer in update using cluster-local YAML outside generated directories. Test existing topology, repeat runs and exact generated vars. Run both update routes.
4. Prove Forgejo issuance against step-ca. Update DNS, topology, settings and ingress pages, release note and checklist. Graduate after the specification merges.

No authorization changes. Only topology selects the default. The rendered manifests supply evidence of availability.
