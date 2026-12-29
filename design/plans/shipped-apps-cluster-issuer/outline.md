# Outline

Status: approved 2026-12-29

**Why:** a cluster can now pick its certificate issuers, but the apps we ship ignore the choice and always ask for `letsencrypt-dns01`.

**What changes:** a shipped app uses its cluster's issuer. If an app asks for an issuer the cluster doesn't run, `check` says so before anything reaches the cluster.

**Demo moment:** a cluster lists only your company's CA, you add Forgejo, and it gets its certificate from that CA with no patch.

**How a cluster says which issuer:**

- **With one listed issuer, nothing to say.** The apps use that one.
- **With several, or with an issuer you made yourself, the cluster names one:**

```yaml
# topology/clusters/production.yaml
certificates:
  issuers: [company-ca, letsencrypt-dns01]
  default_issuer: company-ca
```

- **With several and none named,** `check` fails only if a shipped app needs one, and the message says what to add.
- **With none,** a shipped app that needs a certificate is refused by `check`, with the reason.

**What stays the same:** `autark8s update` keeps every running app on `letsencrypt-dns01` (writing `default_issuer: letsencrypt-dns01` on clusters that have it among several or by hand), so no running app changes issuer. An adopter's own patch on an app still wins.

**Turned down:**

- **The first issuer in the list.** The list is sorted by name, so adding `company-ca` would quietly move every app to it.
- **A choice for each app.** A patch already does that, for the rare app that needs another issuer.
- **A second Kustomize check in `cluster sync`.** Apps reach a cluster by a push, not by a sync, so `check` before the push or in CI is early enough without duplicating Kustomize evaluation in Go.

**A missing issuer is an error, not a warning.** `check` also counts an issuer that you define yourself in the cluster's manifests, and one that still waits for its DNS credentials. What it can't see is an issuer made by hand, outside the repo: an app that relies on one would start to fail `check`. I accept that, because such an issuer is lost when the cluster is rebuilt.

**How we'll know:** the next cluster you run with an issuer other than Let's Encrypt needs no patches on our apps.

**Size:** one pull request, proven live with the private CA of the dev platform. It is planned for v0.3.0, together with 1705.
