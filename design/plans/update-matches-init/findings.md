# Findings

Released CLIs and their own `update`, on throwaway projects with one cluster, 2026-12-23. Runs: v0.0.4 to v0.1.0, and v0.0.4, v0.1.1 and v0.1.3 to v0.2.0. Every update ended without a stop.

- **The hosts' alert rules match** in all three projects taken to v0.2.0.
- **Versions `update` to v0.2.0 leaves behind:**

  | What                                 | After `update` | Fresh   |
  | ------------------------------------ | -------------- | ------- |
  | `community.crypto`                   | 3.6.1          | 3.7.0   |
  | The `yq` image, Alertmanager's patch | 4.54.3         | 4.55.1  |
  | The Forgejo image                    | 15.0.12        | 15.0.14 |

- **Comments and descriptions differ** in `autark8s.yaml`, `mise.toml` and `outputs.tf` at v0.2.0, and in `.gitignore` and `mise.toml` at v0.1.0.
- **The DNS settings files stay** after `update` to v0.2.0: its notes leave them to the adopter.
- **Two fresh projects of one version differ** in keys, certificates and secrets, and once `mise lock` has run in `uv.lock`, which holds a time, and `mise.lock`, which holds its digest.
- **Not run:** v0.0.5 to v0.0.7 and v0.1.2 as starts, the candidates, `infra:openbao` and `infra:alloy:write-remote`.

## The working tree, at f5c7d7eb

Projects made by the released v0.1.0, v0.1.1, v0.1.3 and v0.2.0, updated by the working tree as v0.2.1 with the tests' fake releases, 2026-12-23.

- **From v0.2.0:** every file matches a fresh project's, but for keys and certificates.
- **From v0.1:** what v0.2.0's update left behind, above, and the files `autark8s cluster sync` writes.
- **Projects made by v0.1.0, v0.1.1 and v0.1.3** differ from each other in versions only.
- **A CLI stamped with an unreleased version can't run `cluster add`:** it verifies the modules of its release on GitHub. The fresh project was made by the same source stamped v0.2.0.
- **A v0.1 project whose platform artifact has no digest keeps none:** `update` moves a digest only where there is one. The test has to pass one.
- **One cluster can't hold every component:** `infra:alloy:write-local` excludes `infra:alloy:write-remote`, and `infra:openbao` needs a data disk. The older project needs two clusters.
- **The released CLIs need the network to make a project:** v0.1.0 verifies the OpenTofu modules on GitHub, and v0.2.0 also reads GitHub's SSH host keys. With one cluster and nearly every component, v0.1.0 takes 6 s and v0.2.0 8 s.
- **Five versions a starter pins** changed between v0.1.0 and f5c7d7eb: `community.general`, `community.crypto`, `community.sops`, `yq` and Forgejo.

## The adopter's walk, 2026-12-23

A project with three clusters, an adopter's edits and one conflict, from v0.1.0 to v0.2.0 with the released CLIs and every manual step that applied, then to #1115 at fda1035b as v0.2.1 with the tests' fake releases.

- **Both updates end cleanly.** The first takes 2 min 13 s with the tools installed, the fresh project included. The tools take 5.5 GB and 81 s once.
- **Every manual step that changes files can be scripted.** Only the removal of `dns.tf` comes from a command that needs a provider, and `git rm` does the same to the files.
- **The second update adds no difference.** What is left at v0.2.1 is what was left at v0.2.0:

  | Left behind                                                                          | Brought by             |
  | ------------------------------------------------------------------------------------ | ---------------------- |
  | Three Ansible collections, `yq`                                                      | `update` raising them  |
  | Forgejo, a starter app's version                                                     | nothing: the adopter's |
  | Links to v0.1's docs in `AGENTS.md`                                                  | a step                 |
  | Comments in `autark8s.yaml` and `mise.toml`, a description in `outputs.tf`           | a step                 |
  | `repo.known_hosts` for a project on github.com                                       | a step                 |
  | The `aws` and `azurerm` providers in `versions.tf` and its lock, after `dns.tf` went | a manual step          |

- **Order is not a difference:** entries of a `kustomization.yaml`, keys of `autark8s.yaml` and rules of a group follow the order of the commands.
- **GitHub's host keys are in the CLI** (`cli/internal/gitrepo/known_hosts.github`), so a step can write them without a network.
- **`update` checks the digests a project pins:** the fake releases have to answer the real digests of the released version.
- **`cluster sync` contacts the DNS provider once one is stated,** in a dry run too. Only `--files-only` and `--check` stay on the machine.
- **`gitleaks` takes some hostnames for API keys;** `example.com` names pass.
