# Iteration 4: the v0.1 DNS components leave the catalogue

Status: built, in review. Approved 2026-12-21.

Serves [outline.md](../outline.md): a cluster's DNS is stated. Tracker: [#836](https://github.com/a-h-i/autark8s/issues/836). Builds on iterations 2 and 3.

**The goal is one thing:** a cluster made on v0.2 gets its DNS records and ACME certificates by stating `dns`, and no other way is offered or documented. A cluster that came from v0.1 keeps working until its project moves it.

## What holds today

- **The catalogue offers four provider components:** `infra:external-dns:route53`, `infra:external-dns:azure-dns` (`cli/internal/component/external_dns.go`), `infra:cert-manager:route53`, `infra:cert-manager:azure-dns` (`cert_manager.go`). `cluster component add` takes them on any cluster, also one that states `dns` (`cli/internal/project/component.go`, `checkFits`).
- **`cluster add` writes no `dns.tf`** and names stated `dns` (`cli/autark8s/cmd/cluster/add.go`). The components are the only v0.1 way a new cluster can still take.
- **A cluster that states `dns` gets its bridge, external-dns and issuer once its writer file exists:** `kubernetes/<c>/controllers/dns-<provider>.sops.yaml` (`cli/internal/entail/dns.go`, `written`). Without it sync notes the provider and renders none of them.
- **Sync refuses a cluster that has a writer file and still lists the v0.1 entries** (`refuseOwnDNS`).
- **`examples/reference` and `fixture-projects/forgejo` state `dns` and list the v0.1 components,** with no writer file.
- **The starter gives every new project `azure-dns-vars.yaml` and `AWS_REGION`** (`cli/internal/project/starter/kubernetes/settings/`), which only the v0.1 provider manifests read.

## Done when

- `autark8s cluster component add <cluster> <one of the four>` is refused, with a line that names stated `dns` and `docs/project/dns.md`. The catalogue's list and `docs/cli/autark8s.md` no longer show them.
- A project that lists the v0.1 entries builds, passes `check` and syncs exactly as before this change.
- `examples/reference` is on the v0.2 way: each cluster with DNS has its writer file and the generated entries, and lists no v0.1 DNS entry. `autark8s cluster sync <c> --check` finds no difference.
- A project from `autark8s init` holds no `azure-dns-vars.yaml` and no `AWS_REGION`.
- `docs/capabilities/dns-and-certificates.md`, `docs/quickstart.md` and `docs/capabilities/README.md` describe stated `dns` only.
- A release note under Breaking says the four components can't be added, that a cluster listing them keeps working through v0.2 and stops with v0.3.0, and points at the runbook.

## Scenarios

1. **A removed component is refused.** Given a v0.2 project with a cluster `a`. When the person runs `autark8s cluster component add a infra:external-dns:route53`. Then the command fails, changes no file, and its message names `dns` in `autark8s.yaml` and the DNS page. The same for the other three names.
2. **The self-signed issuer stays.** Given the same project. When the person adds `infra:cert-manager:selfsigned`. Then it is added as on v0.1.
3. **A cluster from v0.1 is left alone.** Given a project whose cluster lists v0.1's external-dns and DNS-01 entries and has no writer file. When the person runs `check` and `cluster sync <c>`. Then both give what they gave before this change, and the cluster's layers build.
4. **A cluster moves one at a time.** Given a project with two clusters on the v0.1 entries. When one of them gets its writer file and loses its v0.1 entries, and sync runs for it. Then that cluster renders the bridge, external-dns and the issuer, and the other is as in scenario 3.
5. **A new project carries no v0.1 DNS settings.** Given an empty folder. When the person runs `autark8s init`. Then `kubernetes/settings/` holds `dns-vars.yaml` with `DNS_DOMAIN` and `ACME_EMAIL`, no `AWS_REGION` and no `azure-dns-vars.yaml`, and the project passes `check`.
6. **A new cluster gets DNS by stating it.** Given that project with `dns.providers` stated, a cluster added, and its writer file made with `autark8s secret new`. When the person runs `cluster sync <c>`. Then the cluster's generated folder lists external-dns, the bridge with the provider's driver, and the DNS-01 issuer, and `check` passes.
7. **The reference project shows the v0.2 way.** Given `examples/reference` as committed. Then no cluster's own `kustomization.yaml` lists a v0.1 DNS entry, `cluster sync <c> --check` finds no difference for each cluster, and each cluster's layers build.

## Decisions

- **A. The manifests under `kubernetes/` stay through v0.2 and are deleted in v0.3.0.** (Ahmed, 2026-12-21.) Why: #809's runbook moves one cluster at a time, which needs a release that holds both ways; a patch holds nothing breaking, so the deletion can't come on the v0.2 line. Rejected: deleting them in v0.2.0 (every cluster would have to move in the same change as the update); deleting them in a v0.2 patch.
- **B. Stating `dns` is the switch, and no component stands for it.** (Ahmed, 2026-12-21.) Why: a component beside stated `dns` is two statements that must agree. Rejected: `infra:external-dns` with no provider as the switch; sync adding components to a cluster's list (derived state written down).
- **C. No new check for "states `dns`, has no writer file".** (Lead, 2026-12-21; changes what the issue proposed.) Why: a cluster that serves nothing outside states `dns` for its zone and API record, takes the self-signed issuer, and rightly has no writer; a check could not tell it from a forgotten file. Sync's note stays.
- **D. `fixture-projects/forgejo` stays on the v0.1 entries until v0.3.0,** and `examples/reference` moves. (Lead, 2026-12-21.) Why: the reference is what adopters copy; the fixture is the only thing that still builds the v0.1 manifests, which v0.2 ships. Cost: the image scan keeps its one exception for the bridge until then.
- **E. `autark8s update` gets no step.** An existing project keeps its files and its entries; the runbook moves it.

## Not here

- Deleting the v0.1 manifests, the `dns-provider` check and `forgejo`'s v0.1 entries: v0.3.0.
- `docs/project/dns.md` and the observability pages: #811.
- Nested zones at two providers: #814.

## Known unknowns

- Answered: the checks do not build `examples/reference`'s clusters. `tests/scripts/kubernetes-clusters.bats`, `ingress-dns.bats` and `autark8s check` run on `fixture-projects/forgejo`. Scenario 7 has its own test, in `tests/scripts/dns-components.bats`.
- The writer files of `examples/reference` hold credentials: they are made with `autark8s secret new`, as an adopter's are, never by hand. They hold empty values, which nobody can fill in (the example keys have no private half), so the `sops-encrypted` check would fail on them; no check runs on the reference.

## Built

- **Scenarios 1, 2, 5, 7** have tests in `cli/internal/project/component_test.go`, `starter_test.go` and `tests/scripts/dns-components.bats`; 1, 5 and 7 failed before the change. **Scenarios 3, 4 and 6** describe what sync already did: their tests (in `dns-components.bats`) pass before and after, and guard the change.
- **The refusal** is `component.Removed` (`cli/internal/component/removed.go`), asked by `project.AddComponent` before it looks for the component. Its message names `dns` in `autark8s.yaml`, the writer file and the DNS page.
- **`examples/reference`:** both clusters that serve outside use the provider `main` (Route 53), where `production` used Azure; Forgejo moves to `git.apps.example.com`, so the patch that added `git.example.com` to external-dns's filter goes and `production`'s `dns.app_zones` stays `[apps.example.com]`: no cluster writes an apex zone. The generated entries and TSIG files come from `cluster sync --files-only`.
- **`scripts/diagrams`** ignores a folder sync made in `generated/` (`external-dns-main`): the reference now lists one, and the generator had no id for it.
- **The refusal at `refuseOwnDNS` and step 2 of the runbook** disagreed with each other and with the code: a cluster that still runs v0.1's external-dns has no writer file until the merge that removes its entries. Both now say so.

## Risks

- **The specimen in `cli/internal/project/component_test.go` is `infra:external-dns:route53`.** Five tests use it as the component with a resource, a secret and a `components:` entry. They move to another such component; none is deleted to get the change through.
- **A project made on v0.2 before this change** holds `azure-dns-vars.yaml`; nothing removes it, and it harms nothing.
