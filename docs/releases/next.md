## Fixed

- `autark8s-check`'s `kustomize` check no longer fails on an object that opts out of Flux's substitution (`kustomize.toolkit.fluxcd.io/substitute: disabled`) and holds shell text such as `${1?usage}`. It leaves the object as built, as Flux does.
