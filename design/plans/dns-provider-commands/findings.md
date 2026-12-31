# DNS by command: findings

Read at `124b6c4d`, and the section on the CLI again at `31039047`. Tried with mise 2026.12.18 in a scratch folder, on the published rfc2136 driver.

## Drivers and ADI

- **All four drivers answer `describe`** with no settings, credentials or account ([#2097](https://github.com/a-h-i/autark8s/pull/2097)). The released ones, azure, google and route53 0.2.0 and rfc2136 0.1.0, refuse it with `unsupported` and exit status 1.
- **A credential is of the type whose required fields are all there,** and a caller refuses one that fits no type or several (`adi/proto/autark8s/adi/v1/adi.proto:181`).
- **The suite's fake driver does not describe itself** (`cli/internal/dns/dnstest`). Its version is `1.2.3`.

## The pin

- **`mise config set` writes the alias and the three pin keys,** and kept the file's comments and entries.
- **mise can't read a tool entry without a `version`,** so `mise config set` has to write that key first. With the version alone, `mise latest` gives autark8s's own release. A run killed between two of these calls would leave such a pin.
- **`mise latest autark8s-dns-rfc2136` gives 0.1.0** once the alias, the prefix and the expression are in the file.
- **`mise lock <driver>`** added the driver to `mise.lock` for each platform and left the other tool's entry alone.
- **`yq`'s `load_str`** puts a file's exact text in the JSON, with and without a last line end. Tried with a made-up file.
- **`mise use` with the same options fails:** it looks for a release of autark8s itself.
- **mise passes over a release less than a day old.** Only `autark8s` is excepted (`cli/internal/project/starter/mise.toml.tmpl:29`, `docs/releases/v0.1.0.md:35`).

## In the CLI

- **No command asks for a hidden value today.** Prompts echo (`cli/autark8s/cmd/interact/interact.go:128`).
- **The check that a new file is encrypted is too weak here** (`cli/internal/secrets/secrets.go:228`). It passes a field that is empty, public or missing from the file, and takes any text that starts with `ENC[` for encrypted.
- **`secrets.Encrypt` gives the encrypted text back without writing it** (`:31`). It has three callers, and `StageNew`, which checks and writes, has three more.
- **A failing tool's stderr is in the error** the CLI shows (`cli/internal/tool/tool.go:243`), sops's too.
- **Opening a driver calls `capabilities` at once** (`cli/internal/dns/driver.go:43`), whose answer may depend on the settings. `Open` has one caller, `openAll`.
- **`dns.For` works on a cluster with unsaved changes,** of its own file and of `autark8s.yaml`: it takes a `model.Resolved`. `cluster signal add` uses it so.
- **`dns` imports `model`, and `entail` too,** so a rule in `model` can't ask a driver.
- **`entail` asks the disk whether a writer file is there** (`cli/internal/entail/dns.go:608`, `:623`), not the texts its plan holds.
- **`entail` refuses a driver that reports the version `dev`** once its writer file exists (`cli/internal/entail/dns.go:543`).
- **The flow of a cluster change that writes the files that follow** is in `changeSignals` (`cli/autark8s/cmd/cluster/signal.go:93`), for two commands.
- **`dns.For` refuses a `dns.writers` entry with no zone, and `entail` a listed writer file that is gone** (`cli/internal/dns/want.go`, `cli/internal/entail/dns.go:623`).
- **With no provider left, `entail` keeps the `external-dns` namespace only while the TSIG file is listed** (`cli/internal/entail/dns.go:464`, `:573`), not while a writer file is. Read, not run: Flux would then have a Secret with no namespace.
- **`Files.Save` writes new files before changed ones** (`cli/internal/model/files.go:190`), so a writer file can land before its identity.
- **`Settings.Save` writes `autark8s.yaml` in place.** That is the facade's accepted limit, and this plan does not change it.
- **The names of the built-in drivers** are in one list, for their images (`cli/internal/entail/dns.go:69`).
