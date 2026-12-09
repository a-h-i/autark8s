## Breaking

- The smartctl exporter's SELinux policy runs smartctl, and only smartctl, in its own domain. Before, the exporter could run any of the distribution's disk tools, such as `mkfs` or `fdisk`, with their right to write to a drive. `autark8s-selinux-smartctl-exporter` 0.1.1 relabels `/usr/sbin/smartctl` with a local file context, which `semanage fcontext -l -C` lists. The host playbook doesn't upgrade an installed policy: on each host, run

  ```sh
  dnf upgrade 'autark8s-selinux*'
  systemctl try-restart smartctl-exporter
  ```

## Changed

- Flux refuses the platform's Kubernetes artifact without a valid cosign signature from the platform's release workflow, and the autark8s tools verify it the same way before they use it. Flux's source-controller must reach `rekor.sigstore.dev`. `autark8s add cluster:kubernetes` writes the check for an artifact at `oci://ghcr.io/<owner>/<repo>/kubernetes`; any other address is not verified, and the command warns. For a cluster made before this release, add the block below to the `OCIRepository` in `kubernetes/<cluster>/<cluster>.autark8s.yaml`, under `spec:`:

  ```yaml
  # Flux takes the release only with a valid cosign signature from the platform's release workflow.
  verify:
    provider: cosign
    matchOIDCIdentity:
      - issuer: '^https://token\.actions\.githubusercontent\.com$'
        subject: '^https://github\.com/a-h-i/autark8s/\.github/workflows/release\.yaml@refs/(tags/v.+|heads/main)$'
  ```
