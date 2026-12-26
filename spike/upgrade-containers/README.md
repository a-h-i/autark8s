# Spike: `cluster upgrade` on Talos nodes in containers

Scratch code, not to ship.

```sh
mise run build:cli
mise x -- spike/upgrade-containers/spike.sh all
```

`spike.sh down` removes what a stopped run left.
