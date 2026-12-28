Status: draft

# Generated secrets: scenarios

Step 1 of [the outline](../outline.md). The scenarios are written with the recommended answer to each [open question](../decisions.md#open-questions), so another answer changes them.

## What the command does

```sh
autark8s secret new --k8s-secret my-app/admin kubernetes/production/apps/my-app/admin.sops.yaml username --generate password
```

`username` is left empty, as today. `password` gets a random value.

## Scenarios

**1. The keys I choose are filled in, and the others are left to me**

- **Given** an app that needs a `username`, which I know, and a `password`, which nobody has to know
- **When** I run the command above
- **Then** the new file has a value for `password`, and `username` is empty
- **And** the command names `password` as generated, and prints the command to fill in the rest
- **Proof:** a unit test of the file's content before it is encrypted

**2. Nothing is left to fill in**

- **Given** an app that needs only passwords
- **When** I name every key with `--generate`, and none without it
- **Then** the command names the keys it generated and asks me for nothing: the file can be committed as it is
- **Proof:** a unit test of what is printed, for a file with nothing left and for one with a key left

**3. A generated value works wherever I put it**

- **Given** two keys to generate
- **When** the file is made
- **Then** each value is 64 characters, all of them `0` to `9` or `a` to `f`, and the two differ
- **Proof:** a unit test of the function that makes a value

**4. A key that SOPS would leave readable is refused**

- **Given** a file outside `kubernetes/`, where SOPS does not encrypt a key that ends in `_unencrypted`
- **When** I name such a key with `--generate`
- **Then** the command refuses, names the key, and writes no file
- **Proof:** one more line in the table of refusals that `secret new` is tested with

## The value is never shown, and never on disk in plain text

This holds for `secret new` itself. What the build must show:

- **By how the code is cut:** the value is made where the file's content is put together, and goes from there to `sops` on its standard input. The part that prints gets the names of the keys and never a value. The review checks this in the code.
- **By the tests that exist:** `cli/internal/secrets` has a test that an encrypted file holds no plain value. Scenario 4 closes the one way around it.
- **By one run, at acceptance:** see [below](#shown-at-acceptance).

**Where it ends:** `sops edit`. A person who fills in `username` opens the whole file, so the generated password is on their screen, and in a temporary file that may be on disk ([#881](https://github.com/a-h-i/autark8s/issues/881)). A file with nothing left to fill in never goes there. The pages must not promise more than this.

## Not covered

- **What `secret new` does already:** encrypting, the refusal of a file that exists, of a key given twice and of a name that is no key. `--generate` goes through the same checks, and a command with no key at all is still refused.
- **Replacing a value,** and adding a generated key to a file that exists.
- **A length or a set of characters of one's own.** A key that needs another form is filled in by hand.
- **[#881](https://github.com/a-h-i/autark8s/issues/881)** stays open.

## For the builder

- **[#1689](https://github.com/a-h-i/autark8s/pull/1689) adds `secrets.Password()`,** which returns this value. Use it, and write no second one. If this step is built first, it brings that function.
- **The command takes at least two arguments today.** With `--generate`, the path alone is enough.
- **[#1681](https://github.com/a-h-i/autark8s/pull/1681) tests that every flag completes or is a named exception.** `--generate` takes free text, so it needs a line there.
- **The pages that change with it:**
  - [adding an app](../../../../docs/runbooks/add-an-app.md), which asks for every value;
  - [your own OpenTofu roots](../../../../docs/project/your-own-opentofu-roots.md), where the state passphrase is a random one;
  - [the concept page](../../../../docs/concepts/secrets.md) and [the design page](../../../secrets.md#4-adding-or-changing-a-secret);
  - the starter's `AGENTS.md`, so that an agent in an adopter's project generates a password and does not ask for one;
  - the command's help, its generated page, and a release note.
- **Leave the observability pages alone.** #1689 changes them.

## Shown at acceptance

In a throwaway project, deleted afterwards: the command of scenario 1 and that of scenario 2, with what each printed, and the two files, where every generated value reads `ENC[...]`.

No cluster run: an app reads this Secret as it reads every other one. That an app starts with it is seen with the next app added to one of the maintainer's projects, as the outline says.
