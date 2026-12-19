Status: approved 2026-12-19

# Plan

**Outline:** [outline.md](outline.md)

## Goals

- A new project receives the platform dashboards for the release pinned by `autark8s init` (the CLI release by default).
- Updating a project delivers the dashboards for each platform release it takes, preserving adopter changes and surfacing conflicts for review.
- Grafana reads dashboard files from the adopter's repository, with the existing maintainer connection unchanged.
- Adopters can configure another supported Git host, including one reachable only inside their environment, and know what that host does or does not automate.
- The Project documentation describes file ownership, release updates and sync setup; the current published URL remains valid.

## Architecture

```mermaid
flowchart LR
    source[Platform dashboards] -->|release assets| cli[autark8s CLI release]
    cli -->|init: current set| project[Adopter project dashboards]
    cli -->|update: add or three-way merge| project
    project -->|Git host chosen by adopter| sync[Grafana Git Sync]
    sync --> grafana[Adopter Grafana]
    grafana -->|GitHub PR flow, or host review flow| project
```

- **Release delivery:** Keep `dashboards/` at the repository root as the canonical source. Generate the current `init` assets and release update payloads from it, and check generated files for drift. Historical release copies remain as immutable merge bases for `autark8s update`. Use the CLI's existing project-file path. `autark8s init` uses dashboard assets embedded in the running CLI release; a development build embeds the dashboards from the checkout it was built from. Both are generated from root `dashboards/`, and neither fetches dashboards at runtime. While the existing `--tools` flag still allows a different release pin, init refuses a mismatch before writing files; #791 removes that adopter-facing option. `autark8s update` uses release-specific steps to add new dashboards and three-way merge changed dashboard JSON, using the project's last shipped version as the merge base. Conflicts use the existing stop-and-resolve flow. This keeps runtime sync independent of the platform repo and reuses the mechanism that already updates adopter-owned files.
- **Project layout:** Keep the existing platform paths such as `dashboards/ci/` and reserve `dashboards/project/` for adopter-created dashboards. Future release updates touch only platform-owned paths; Grafana keeps the existing visible platform folder hierarchy when the tree is synced.
- **Grafana sync:** Grafana syncs the adopter repository's dashboard tree. The base keeps GitHub enabled and its current egress. For another host, an adopter patches the Grafana `HelmRelease` in `apps/lgtm/grafana-patch.yaml` to enable Pure Git and adds a project-owned `CiliumNetworkPolicy` to the app layer for that host. This follows the documented project override path for HelmRelease patches and app resources. The docs describe GitHub's provider integration and Pure Git's compatible Git-over-HTTPS path, with the review behavior made explicit: GitHub retains provider-integrated PR creation; with Pure Git, Grafana pushes a branch and the adopter opens the PR or MR on their host.
- **Ownership and trust:** The platform supplies versioned dashboard content through a verified CLI release. The adopter's repository is the source Grafana reads and writes. Grafana never needs access to `a-h-i/autark8s`; changes remain in the adopter's normal Git review boundary.
- **Documentation:** Add a Project page for the dashboard tree and its lifecycle. Move the current Grafana connection steps into it, add provider alternatives using supported tabs, and retain the current published URL in `web-docs/nav.yaml`. Link from the observability capability and design page where readers need the setup.

The update-snapshot approach is preferred over a new OCI dashboard artifact or live fetch from the platform repository: snapshots already apply release changes to adopter projects, while a live fetch would reintroduce a platform-host dependency and a new artifact would need separate verification and transport rules.

## Iterations

### 1. Release-matched dashboards in adopter Grafana

- **Outcome:** A new or updated project contains the dashboards matching its pinned release, and Grafana syncs them from that project's repository; the adopter can use the platform dashboards and keep their own alongside them.
- **Holds:** CLI initialization and release update steps, project layout, Grafana Git Sync guidance for GitHub and another supported host, release notes, reference project updates, and relocation of the current runbook with its URL preserved. Replaces the platform-repository `main` sync instructions.
- **Done when:** A project initialized with the v0.2.0 CLI has v0.2.0 dashboards, and an adopter project pinned to v0.1.1 updates to v0.2.0 with the complete dashboard tree, preserving the intended visible folder hierarchy and adopter-owned files; Grafana Git Sync from the project repository works with GitHub and Pure Git, UI edits follow each host's review process, and the maintainer connection still syncs platform dashboards. Docs explain the different review capabilities of the supported Git paths. Candidate-only update and live sync proofs are deferred to issue #789 and must pass before the v0.2.0 release is tagged.
- **Watch:** Keep root dashboard JSON as the canonical source and make generated or embedded release assets reproducible. Do not silently overwrite adopter edits. Verify the Pure Git branch workflow against the pinned Grafana version before documenting it.

## Calls made without the user

1. Keep root `dashboards/` as canonical and generate starter/current-release assets from it; preserve prior release copies only as update merge bases. Use release-specific `autark8s update` steps rather than a new dashboard artifact. Existing update steps already add and three-way merge project files; the v0.2 dashboard payload is about 88 KiB, and direct repository sync is the problem being removed.
2. Separate platform and adopter dashboards under distinct paths so release steps never take ownership of adopter-created files.
3. Keep the network policy open to GitHub in the base. Another Git host remains an adopter overlay/configuration choice, as the outline and decisions specify.

## Left to the builder

- Use the existing platform paths and reserve `dashboards/project/` for adopter dashboards. Implement the checked asset-generation path from canonical root dashboards.
- Embed root dashboard assets in release and development CLI builds, with a temporary refusal for a mismatched release pin if #791 has not removed `--tools` yet.
- Verify the precise Pure Git branch workflow against the pinned Grafana OSS version and the project-side Grafana HelmRelease and egress overlays.
- Prove the release-to-project update and Git Sync round trip live, including an update with an adopter edit.
