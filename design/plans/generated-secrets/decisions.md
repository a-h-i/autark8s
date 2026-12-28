# Decisions

What the maintainer agreed is in [the outline](outline.md). Each question below becomes a decision here once the maintainer has answered it.

## Fixed for step 1

- **Decided (maintainer, 2026-12-28):** the value is never printed and never on disk in plain text. Replacing an existing value is not in step 1, and a file that exists is still refused. Nothing runs in the cluster. [#881](https://github.com/a-h-i/autark8s/issues/881) is not fixed here.

## Open questions

All five wait for the maintainer.

### 1. How does a person say which keys are generated?

- **A. A flag that names the key, repeated (recommended):** `secret new <path> username --generate password`. Each key is named once, with or without the flag.
- **B. A mark on the key:** `secret new <path> username password=random`.
- **C. A flag for the whole file:** `secret new <path> password --generate`. The smaller version: every key in the file is generated, or none.

**Why A:** the keys stay as they are today, and there is one flag to learn, repeated as `--host` and `--only` are. 1Password's `op item create` has the same shape: `--generate-password`, beside fields that are given.

- **Its cost:** in the file, the generated keys come after the others. In a file that mixes both, filling in the rest opens the generated value in an editor ([#881](https://github.com/a-h-i/autark8s/issues/881)).
- **Against B:** `key=value` reads as "type the value here", as it does in `kubectl create secret`. Sooner or later a person types a real password into their shell history.
- **Against C:** an app often wants `username` and `password` in one Secret, as [Alloy's credential](../../../docs/capabilities/observability.md) does. C can't make that file. In return its generated value never meets an editor.
- **What would change it:** if no value may ever reach `sops edit` while #881 is open, take C.

### 2. How long is a value, and of which characters?

- **A. 64 characters, `0-9a-f`: 256 bits (recommended).** What `openssl rand -hex 32` prints.
- **B. 32 characters, `A-Za-z0-9`: 190 bits.** Shorter, and needs code of its own to pick characters evenly.
- **C. 26 characters, `A-Z2-7`: 130 bits.** Go's own `rand.Text()`, so no code at all.

**Why A:** no character needs escaping in a connection string, a URL, a shell word or YAML. The adopter pages already tell people to use this form, and [#1689](https://github.com/a-h-i/autark8s/pull/1689) adds the function for it, so step 1 adds none.

- **`generate.go` today does not fit.** `Passphrase()` is 24 bytes in base64, 192 bits. About 64% of such values hold a `+` or a `/`, which breaks a URL.
- **Its cost:** a value is long. One in about 1.6 trillion reads as a number in YAML when it is pasted without quotes: all digits, or digits around one `e`.
- **Against C:** a program that wants a key of at least 32 characters refuses it.
- **What would change it:** an app of the maintainer's that refuses 64 characters, or asks for a capital letter or a symbol.

### 3. What does the command print?

After the line `created <file>`, as today:

- **A. The generated keys, and the edit command only when a key is left (recommended).**

  ```text
  created kubernetes/production/apps/my-app/admin.sops.yaml
  generated password
  fill in its values with: mise exec -- sops edit kubernetes/production/apps/my-app/admin.sops.yaml
  ```

  With nothing left, the last line is not there.

- **B. The same, and the last line names what is left:** `fill in username with: ...`.
- **C. The same as A, and with nothing left a line that says to commit the file.**

**Why A:** the line of today stays as it is, and a missing line can't send anyone into an editor for nothing.

- **Its cost:** "its values" is loose when one is filled in already. The line above it says which, and the `sops-encrypted` check fails until the rest are filled in.
- **What would change it:** someone who overwrites a generated value because of that line. Then B.

### 4. Is a key that SOPS leaves readable refused?

SOPS does not encrypt a key that ends in `_unencrypted`, except in a cluster's files under `kubernetes/`. Tried on 2026-12-28 with a placeholder value and the reference project's rules: under `tofu/` the value stayed plain.

- **A. Refuse it with `--generate` (recommended).** One condition and one line in a test.
- **B. Leave it, and say so in the help.**

**Why A:** "never on disk in plain text" is then true without an exception.

- **Its cost:** a refusal that hardly anyone will ever meet.
- **What would change it:** nothing I know of. It is the first thing to cut if the step has to be smaller, and scenario 4 goes with it.

### 5. What proves the part that meets SOPS?

- **A. No new test with SOPS (recommended).** The unit tests show what goes in, the existing tests show that what goes in comes out encrypted, and one run at acceptance shows the whole.
- **B. One more case in the existing test of `secret new`,** which runs the real `sops`: the generated key reads `ENC[...]`.
- **C. A live run on the dev platform,** where an app starts with the generated password.

**Why A:** step 1 changes the content that is encrypted, not how.

- **Its cost:** no automatic test runs the new flag through SOPS from end to end.
- **What would change it:** a build that has to touch the encryption. Then B.

## The smaller version: a page and no code

A generated value can be set today, with two commands and nothing built:

```sh
autark8s secret new --k8s-secret my-app/admin <file> password
openssl rand -hex 32 | jq -R . | mise exec -- sops set --value-stdin <file> '["stringData"]["password"]'
```

- **Recommended all the same: build step 1.** The outline asks for one command, nobody remembers the second line, and the code is one flag on a function that is there.
- **What would change it:** if step 1 grows beyond the four scenarios, write this in the runbook instead.
- **Not run:** the second line is put together from the help of the pinned `sops`.
