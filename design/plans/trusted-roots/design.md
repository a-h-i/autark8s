# Trusted roots: what is left

Status: approved 2026-12-18

**The outline:** [outline.md](outline.md). **How it works today, and why:** [design/trusted-roots.md](../../trusted-roots.md). A caller that runs in one of a cluster's layers gets its patch in the platform's `controllers/trust-roots/callers/`, which the `controllers` and `apps` layers already list. Flux's source of the platform's artifact can't ([iteration 5](#5-flux-and-the-registry-behind-a-private-root)).

## What keeps holding

- `trust.roots` is the only place a project names a root for its hosts, nodes and pods.
- A caller that gets a private root keeps the public roots it trusts today.
- A project that names no root renders, applies and runs exactly as it does today.
- Taking a root away removes it from every place the platform put it.

## Iterations

- **They don't depend on each other.**
- **Each is one pull request** that changes the docs it affects and adds its release note.
- **Each "Done when" has two parts:** what the checks and tests show, and a named run on a live machine, with its evidence in the pull request. [The dev platform's `full` stage](../../../docs/contributing/dev-platform-tests.md#the-full-stage) already brings up a cluster with a root, a store and sign-in to Grafana behind it. It is started by hand.

### 4. Sign-in and routes behind a private root

- **Outcome:** a person signs in to Grafana and Radar through an identity provider behind the root; a remote cluster's Alloy sends to the observability cluster; a new cluster's OpenBao takes sign-in.
- **Holds:** the patches of Grafana, Radar, OpenBao's first-time sign-in settings and Alloy on a cluster.
- **Done when:** Checks: the fixture renders each patch. Live: each sign-in works against the dev platform's identity provider, and a remote cluster's logs arrive.
- **Watch:**
  - The `full` stage gives Grafana the bundle with a patch of its own, through `SSL_CERT_FILE` (`e2e_full_sign_in` in [full.sh](../../../tests/e2e/full.sh)). Grafana's own setting, `tls_client_ca`, has not been tried. The stage's patch goes once the platform has one.
  - OpenBao's sign-in settings are written once, when the cluster is new.

### 5. Flux and the registry behind a private root

- **Outcome:** a cluster takes the platform's artifact and its images from parties behind the root.
- **Holds:** the CA for Flux's artifact sources; zot's sync.
- **Done when:** designed when it is reached.
- **Watch:**
  - An artifact source takes its CA from a reference of its own, `certSecretRef`, not from the `flux-system` Secret.
  - The source of the platform's artifact has to trust the root before it can fetch the artifact, and trust-manager and the callers' patches come in that artifact. So its CA has to be in the project's own files, beside the source that the CLI writes (`cli/internal/project/kubernetes/autark8s.yaml.tmpl`), and in the cluster before the first fetch.
