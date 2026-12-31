# DNS providers by command: findings

Read at `124b6c4d`. Tried with mise 2026.12.18 in a scratch folder, on the published rfc2136 driver.

## Drivers and ADI

- **A driver of today refuses an unknown operation** with the code `unsupported` and exit status 1. Tried: `autark8s-dns-rfc2136 describe` at 0.1.0.
- **A new operation breaks no caller.** The CLI and the bridge ask only that a driver speaks 1.0 (`cli/internal/dns/driver.go:62`, `adi/bridge/driver.go:34`). The bridge needs no release.
- **The conformance test asks for the newest protocol** (`adi/sdk/conformance/conformance.go:188`), and every driver takes the SDK from the checkout by a `replace`. So the schema, the SDK and all four drivers change together.
- **The released drivers** are azure, google and route53 0.2.0, and rfc2136 0.1.0.
- **Sign-in has two forms** in Route 53 (`adi/drivers/route53/login.go:33`) and Azure (`adi/drivers/azure/login.go:31`), of which exactly one is given.
- **The SDK advertises the baseline and the newest version only** (`adi/sdk/server.go:114`), so raising the newest alone would drop 1.1.
- **ADI's settings can nest and hold yes-or-no values;** credentials are strings (`adi/proto/autark8s/adi/v1/adi.proto:78`). The four drivers need neither.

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
- **Encrypting a new file from memory exists,** with a guard that is too weak here (`cli/internal/secrets/secrets.go:136`, `:228`). It looks only at the fields it is given, passes one that is empty, public or missing from the file, and takes any text that starts with `ENC[` for encrypted.
- **A failing tool's stderr is in the error** the CLI shows (`cli/internal/tool/tool.go:243`), sops's too (`cli/internal/secrets/secrets.go:31`).
- **Opening a driver calls `capabilities` at once** (`cli/internal/dns/driver.go:43`), whose answer may depend on the settings.
- **`Settings.Save` writes `autark8s.yaml` in place** (`cli/internal/model/settings.go:466`). That is the facade's accepted limit, and this plan does not change it.
- **The names of the built-in drivers** are in one list, for their images (`cli/internal/entail/dns.go:69`).
- **`cluster sync` lists the writer file itself** once it exists (`cli/internal/entail/dns.go:745`).
