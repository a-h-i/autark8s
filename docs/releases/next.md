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

## Fixed

- The smartctl exporter's SELinux policy let the exporter run any of the distribution's disk tools, such as `mkfs` or `fdisk`, with their right to write to a drive. `autark8s-selinux-smartctl-exporter` 0.1.1 runs smartctl, and only smartctl, in its own domain, which reads a drive and never writes to it. It relabels `/usr/sbin/smartctl` with a local file context, which `semanage fcontext -l -C` lists. A host gets it at its next update (`docs/procedures/update-a-host.md`); the host playbook doesn't upgrade an installed policy.
