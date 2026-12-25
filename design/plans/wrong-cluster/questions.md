# Questions

For the maintainer. Each has a recommendation, which [design.md](design.md) follows until it is answered.

1. **May a failed command print something on stdout?** Today it prints nothing. A script that checks only whether the output is empty would take `/dev/null` for a path. None of ours does; an adopter's may. The exit code does not change. **Recommended: yes,** with a release note.
2. **Do the `/dev/null` lines leave the pages?** They still help in two cases the command can't cover: Ctrl-C, and an `autark8s` that is not on `PATH`. In the first the operator stopped it on purpose. In the second `kubectl` and `talosctl`, which the same `mise.toml` pins, are most likely missing too. **Recommended: yes,** so a page shows the one line that every other page shows.
3. **Is one run of the `lost3` stage right for the first fault?** The change rests on how a Talos node treats `127.0.0.1`, which was read in the source and not run. A stub of `talosctl` would accept any address, so nothing lower shows it. The stage already destroys `small-cp-1`, the first by name; it gains one `cluster kubeconfig` before the replacement. **Recommended: yes.** Asking each control plane in turn would need no live run, for more code.
