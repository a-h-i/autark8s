# Decisions

What the maintainer agreed for the whole plan is in [the outline](outline.md).

## Step 1, generated secrets

### What step 1 leaves alone

- **Decided (maintainer, 2026-12-28):** the value is never printed and never on disk in plain text. Replacing an existing value is not in step 1, and a file that exists is still refused. Nothing runs in the cluster. [#881](https://github.com/a-h-i/autark8s/issues/881) is not fixed here.

### A flag names each generated key

- **Decided (maintainer, 2026-12-28):** `--generate <key>`, repeated: `secret new <path> username --generate password`. Each key is named once, with or without the flag.
- **Why:** the keys stay as they are today, and there is one flag to learn, repeated as `--host` and `--only` are. 1Password's `op item create` has the same shape.
- **Its cost:** in the file, the generated keys come after the others. In a file that mixes both, filling in the rest opens the generated value in an editor ([#881](https://github.com/a-h-i/autark8s/issues/881)).
- **Rejected:**
  - a mark on the key, `password=random`: it reads as "type the value here", so sooner or later a real password lands in someone's shell history;
  - one flag for the whole file: an app often wants `username` and `password` in one Secret, as [Alloy's credential](../../../docs/capabilities/observability.md) does.

### A value is 64 hex characters

- **Decided (maintainer, 2026-12-28):** 64 characters of `0-9a-f`, which is 256 bits.
- **Why:** no character needs escaping in a connection string, a URL, a shell word or YAML. It is what `openssl rand -hex 32` prints, which the adopter pages already ask for, and [#1689](https://github.com/a-h-i/autark8s/pull/1689) adds the function for it.
- **Its cost:** a value is long. One in about 1.6 trillion reads as a number in YAML when it is pasted without quotes: all digits, or digits around one `e`.
- **Rejected:**
  - 32 letters and digits, 190 bits: it needs code of its own to pick characters evenly;
  - Go's `rand.Text()`, 26 characters and 130 bits: a program that wants a key of at least 32 characters refuses it;
  - `Passphrase()` in `generate.go`, 24 bytes in base64: about 64% of its values hold a `+` or a `/`, which breaks a URL.
- **What would change it:** an app that refuses 64 characters, or asks for a capital letter or a symbol.

### The command says nothing about generated keys

- **Decided (maintainer, 2026-12-28):** neither their names nor their values are printed. The line about filling in stays as it is, and appears only when a key is still empty.
- **Why:** the person has just typed those names.
- **Rejected:** a line that names the generated keys; naming the keys that are left; a line that says to commit the file.

### A key that SOPS leaves readable is refused

- **Decided (maintainer, 2026-12-28):** `--generate` refuses a key that SOPS would leave in plain text.
- **Why:** SOPS does not encrypt a key that ends in `_unencrypted`, except in a cluster's files under `kubernetes/`. Tried on 2026-12-28 with a placeholder value and the reference project's rules: under `tofu/` the value stayed plain.
- **Rejected:** only saying so in the help. "Never on disk in plain text" would then have an exception.

### The proof with SOPS is automated

- **Decided (maintainer, 2026-12-28):** one more case in the existing test of `secret new` that runs the real `sops`. No run by hand at acceptance.
- **Rejected:** unit tests alone, with a run by hand; a live run on the dev platform, since step 1 changes what is encrypted and not how an app reads it.
