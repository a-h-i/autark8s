# autark8s

Kubernetes on servers you run yourself, with everything a server or a cluster runs described in one Git repository.

The name joins *autarkeia*, the Greek word for self-sufficiency, with k8s. Say it "autarkes" (aw-TAR-kess), like the Greek for "self-sufficient".

**Status: early.** The platform's parts arrive one at a time.

## What is here

- [Watching the Hetzner Server Auction](docs/hetzner-auction-watch.md): `scripts/hetzner-auction-watch` alerts when a listed server is good value by your own measure.

## Working here

The tools are pinned in `mise.toml`. Install [mise](https://mise.jdx.dev/), then:

```
mise install --locked
mise run check
mise run test
```

- `mise run check` runs the static checks, one per file in `scripts/check.d/`.
- `mise run test` runs the script tests in `tests/scripts/`.
- The git pre-push hook runs both before every push, and CI runs the same two.

The scripts need bash 5 or later.

## Licence

Copyright (c) 2026 the autark8s authors, listed in [AUTHORS](AUTHORS).

This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0. If a copy of the MPL was not distributed with this file, You can obtain one at <https://mozilla.org/MPL/2.0/>. The full text is in [LICENSE](LICENSE).
