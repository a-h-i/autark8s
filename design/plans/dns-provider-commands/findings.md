# DNS providers by command: findings

Read at `124b6c4d`. Tried with mise 2026.12.18 in a scratch folder, on the published rfc2136 driver.

## Drivers and ADI

- **A driver of today refuses an unknown operation** with the code `unsupported` and exit status 1. Tried: `autark8s-dns-rfc2136 describe` at 0.1.0.
- **A new operation breaks no caller.** The CLI and the bridge ask only that a driver speaks 1.0 (`cli/internal/dns/driver.go:62`, `adi/bridge/driver.go:34`). The bridge needs no release.
- **The conformance test asks for the newest protocol** (`adi/sdk/conformance/conformance.go:188`), and every driver takes the SDK from the checkout by a `replace`. So the schema, the SDK and all four drivers change together.
- **The released drivers** are azure, google and route53 0.2.0, and rfc2136 0.1.0.
- **Sign-in has two forms** in Route 53 (`adi/drivers/route53/login.go:33`) and Azure (`adi/drivers/azure/login.go:31`), of which exactly one is given.

## The pin

- **`mise config set` writes the alias and the three pin keys,** and kept the file's comments and entries.
- **`mise latest autark8s-dns-rfc2136` gives 0.1.0** once the alias, the prefix and the expression are in the file.
- **`mise lock <driver>`** added the driver to `mise.lock` for each platform and left the other tool's entry alone.
- **`mise use` with the same options fails:** it looks for a release of autark8s itself.
- **mise passes over a release less than a day old.** Only `autark8s` is excepted (`cli/internal/project/starter/mise.toml.tmpl:29`, `docs/releases/v0.1.0.md:35`).

## In the CLI

- **No command asks for a hidden value today.** Prompts echo (`cli/autark8s/cmd/interact/interact.go:128`).
- **Encrypting a new file from memory exists,** and refuses a value SOPS would leave readable (`cli/internal/secrets/secrets.go:136`).
- **The names of the built-in drivers** are in one list, for their images (`cli/internal/entail/dns.go:69`).
- **`cluster sync` lists the writer file itself** once it exists (`cli/internal/entail/dns.go:745`).
