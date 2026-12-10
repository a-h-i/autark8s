## Breaking

- The install playbook no longer takes `install_host` and `erase_confirmed`: the hosts to install are the ones the run names, and it installs from whatever Linux a server runs, its installed system included. In a script, `autark8s-ansible install <host> --apply -- -e install_host=<host> -e erase_confirmed=<host>` becomes `autark8s-ansible install <host> --apply`, and several hosts can be named. A script that relied on the install refusing a server that runs from its drives, or one with mounted drives, is no longer stopped by it: only running VMs halt a real run, and `--yes` installs all the same. A script that calls `ansible-playbook autark8s.host.install` itself passes `--limit <host>`, without which the playbook installs nothing, and `-e autark8s_yes=true` for `--yes`. Such a run without `--check` is real: it installs every host the limit matches, `all`, a group or a pattern included, with no dry run and no confirmation beyond `autark8s_yes` for running VMs, where `erase_confirmed` refused it before.
- A host file's `lock_memory` is gone, and `preallocate_memory` takes its place: a VM's memory is allocated in full when it starts, and is no longer locked. A locked VM's QEMU process grew with the guest's disk load until its host ran out of memory. `autark8s update` renames the setting in every `topology/hosts/*.yaml` and keeps its value; a project updated by hand renames it the same way. Each VM restarts once, at its cluster's next `autark8s-tofu <cluster> apply`: the plan shows its memory backing changed. Apply when the nodes can restart.

## Changed

- One package, `autark8s-host` from `rpm.autark8s.org`, now brings every distribution package a host needs, and the roles install none themselves. There is nothing to do to take it.
  - **A host you already have** gets the package on its next `autark8s-ansible host <host> --apply` or `storage <host> --apply`. The `storage` playbook now adds the autark8s repository and EPEL too, as `host` does.
  - **HAProxy stays installed on a host that runs no control plane,** stopped and disabled, where it was uninstalled before.
  - **A dry run of `host` on a host that lacks one of the packages** names the missing packages and shows nothing more until a run with `--apply` installs them. A host that lacks only `autark8s-host` itself gets one line about it and its whole dry run. The dry run of `storage` is complete on every host.
  - **An install needs more of the network:** the new system installs its packages itself at the end of the install, so the server must reach `rpm.autark8s.org` and AlmaLinux's and EPEL's mirrors then, not only `install_tree`.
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

## Fixed

- Mimir 3.2.7 refuses a tenant's Alertmanager config that reads a file (`api_url_file`, `url_file`), so after v0.0.3 no tenant has an Alertmanager and no alert is delivered. The lgtm starter's `alertmanager-patch.yaml` now has a sidecar that renders each tenant's file with the secrets inline into an emptyDir, and Mimir reads that. Tenant configs in git stay as they are. `autark8s update` keeps a file the project has, so it doesn't change `kubernetes/observability/apps/lgtm/alertmanager-patch.yaml`: replace it with the same file of the reference project (`examples/reference/kubernetes/observability/apps/lgtm/alertmanager-patch.yaml`), keeping any change of your own. Flux then restarts `mimir-alertmanager`. The alert `MimirTenantWithoutAlertmanager`, in the starter's `configs/platform-monitoring/lgtm/mimir.yaml`, fires when Mimir rejects a tenant's config; copy it from the reference project's file of that name.
- The smartctl exporter's SELinux policy let the exporter run any of the distribution's disk tools, such as `mkfs` or `fdisk`, with their right to write to a drive. `autark8s-selinux-smartctl-exporter` 0.1.1 runs smartctl, and only smartctl, in its own domain, which reads a drive and never writes to it. It relabels `/usr/sbin/smartctl` with a local file context, which `semanage fcontext -l -C` lists. A host gets it at its next update (`docs/procedures/update-a-host.md`); the host playbook doesn't upgrade an installed policy.

## Notes

- `autark8s update` moves a project to a newer release: it makes the branch `deps/autark8s` with one commit per release, moving every pin and making the changes each release's notes name, and never touches a cluster or a host. A project made at v0.0.2 or v0.0.3 has no `update`: start it with the new CLI, after checking the archive with `gh attestation verify`, as [Updating a project to a newer release](https://autark8s.org/docs/latest/runbooks/update-a-project/) says.
