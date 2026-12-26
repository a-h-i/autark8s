# Open questions

Both are for the maintainer. Neither holds up iteration 1.

1. **Which clusters does `cluster component add` take?** Today it takes any folder under `kubernetes/`. `cluster component add settings app:zot` writes seven files into `kubernetes/settings/apps/zot/`, then fails.
   - **Recommended:** offer the clusters of the topology, with the kind the other commands use. That alone changes nothing the command accepts. Refusing `settings` is a fix of its own.
   - **Otherwise:** a second kind, for clusters that have a `kubernetes/` folder, which must leave out folders such as `settings`.
   - **Needed by:** iteration 4.
2. **Which route delivers completion?** The three are in [the design](design.md#delivery-is-open).
   - **Needed by:** iteration 2.
