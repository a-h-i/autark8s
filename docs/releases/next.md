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
