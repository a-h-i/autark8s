## Breaking

- One package, `autark8s-host` from `rpm.autark8s.org`, now brings every distribution package a host needs, and the roles install none themselves.
  - **An install needs more of the network:** the new system installs its packages itself at the end of the install, so the server must reach `rpm.autark8s.org` and AlmaLinux's and EPEL's mirrors then, not only `install_tree`. Allow them before you install a host.
  - **On a host you already have,** the next `autark8s-ansible host <host> --apply` or `storage <host> --apply` installs `autark8s-host`. That installs the packages the host lacks, and they may upgrade packages it already has.
  - **HAProxy is now on every host.** On a host that runs no control plane it is stopped and disabled, where it was uninstalled before. Such a host lacks it until that run, so its dry run of `host` names the missing packages and shows nothing more. The dry run of `storage` is complete on every host: read it before the `host` run, which applies the storage plan too.
  - A host that has every package and lacks only `autark8s-host` gets one line about it, and its whole dry run.
  - The `storage` playbook now adds the autark8s repository and EPEL too, as `host` does.

## Changed

- Flux refuses the platform's Kubernetes artifact without a valid cosign signature from the platform's release workflow, and the autark8s tools verify it the same way before they use it. The tools also refuse a release on `ghcr.io` whose tag names a commit that is not on the repository's `main` branch. Flux's source-controller must reach `rekor.sigstore.dev`; the tools must also reach `api.github.com`. `autark8s add cluster:kubernetes` writes the check for an artifact at `oci://ghcr.io/<owner>/<repo>/kubernetes`; any other address is not verified, and the command warns. For a cluster made before this release, `autark8s update` writes the block below into the `OCIRepository` in `kubernetes/<cluster>/<cluster>.autark8s.yaml`, under `spec:`, when the artifact is at that address and the cluster has no `verify` yet. The block, for reference:

  ```yaml
  # Flux takes the release only with a valid cosign signature from the platform's release workflow.
  verify:
    provider: cosign
    matchOIDCIdentity:
      - issuer: '^https://token\.actions\.githubusercontent\.com$'
        subject: '^https://github\.com/a-h-i/autark8s/\.github/workflows/release\.yaml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$'
  ```

- mise installs a new release of `autark8s` and `autark8s-tools` without its minimum release age, a day by default: `mise.toml` lists both in `minimum_release_age_excludes` under `[settings]`. `autark8s init` writes it, and `autark8s update` writes it into a project made before this release, where the key is missing. `autark8s update` verifies both archives' build attestation itself before it runs the new release.
- `MimirTenantNearSeriesLimit` warns when a Mimir tenant holds 80% of its series limit for 15 minutes. Mimir's PodMonitor now keeps the series it reads. The rule is in the starter `configs/platform-monitoring/lgtm/mimir.yaml`; a project made before this release copies it from the reference project's file of that name. If your project scrapes `cortex_ingester_memory_series_*` or `cortex_limits_*` with a PodMonitor of its own, remove it, or the alert counts each series twice.

## Notes

- `autark8s update` moves a project to a newer release: it makes the branch `deps/autark8s` with one commit per release, moving every pin and making the changes each release's notes name, and never touches a cluster or a host. A project made at v0.0.2 or v0.0.3 has no `update`: start it with the new CLI, after checking the archive with `gh attestation verify`, as [Updating a project to a newer release](https://autark8s.org/docs/latest/runbooks/update-a-project/) says.
