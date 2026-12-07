## Changed

- `autark8s sops render` says to re-encrypt the secrets only when a path's recipients changed. Rendering over a `.sops.yaml` with the same recipients, such as one written by hand, now says that no secret needs it.
