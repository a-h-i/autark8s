# Findings

Run on 2026-12-31 on `main` at e21386ee, with kubeconform 0.8.0, flux 2.10.2, cosign 3.1.7 and OpenTofu 1.13.13, unless it says otherwise. The projects were throwaway copies of `fixture-projects/forgejo`, and the servers ran on localhost.

## The runner

- **There is no limit today:** 60 checks of 2 s each ended in 2.0 s on 24 threads.
- **Trees are laid out before every run,** also for `--only topology-schema` (`Run` in `cli/internal/check/check.go`).
- **With a build that fails,** `--only` passes `alert-rules`, `alertmanager-config`, `substitution`, `certificate-issuers` and `lb-pools`. They leave the report to `kustomize`, which was not chosen.
- **No two checks conflict:** each writes to its own temporary folder or to a cache made for sharing. gitleaks ran 57 times beside a cache that changed all the time, without a failure. OpenTofu locks its provider cache: of two runs at once, one fetched the archive and the other waited without receiving a byte.
- **Offline with empty caches,** `kustomize` had printed nothing after 50 s.
