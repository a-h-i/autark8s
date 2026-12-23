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
- **Two fresh projects of one version differ** in keys, certificates and secrets only.
- **Not run:** v0.0.5 to v0.0.7 and v0.1.2 as starts, the candidates, `infra:openbao` and `infra:alloy:write-remote`.
