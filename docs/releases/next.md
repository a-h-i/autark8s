## Added

- Each release publishes two OCI artifacts, signed with cosign as the release workflow: `ghcr.io/a-h-i/autark8s/kubernetes`, which a cluster's `<cluster>.autark8s.yaml` pulls, and `ghcr.io/a-h-i/autark8s/tofu`, the OpenTofu module package a cluster's root takes its modules from.
- `autark8s add cluster:tofu --modules` takes an address with `?tag=<release>` and writes it after each module's folder.
