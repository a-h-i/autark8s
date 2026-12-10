## Breaking

- A host file's `lock_memory` is gone, and `preallocate_memory` takes its place: a VM's memory is allocated in full when it starts, and is no longer locked. A locked VM's QEMU process grew with the guest's disk load until its host ran out of memory. `autark8s update` renames the setting in every `topology/hosts/*.yaml` and keeps its value; a project updated by hand renames it the same way. Each VM restarts once, at its cluster's next `autark8s-tofu <cluster> apply`: the plan shows its memory backing changed. Apply when the nodes can restart.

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
