# DNS providers by command: decisions

## The maintainer's

### Three commands, and the writer is one of its own

- **Decided (the maintainer, 2026-12-31):** `dns provider add`, a command that sets `dns.infra`, and `cluster dns-writer add`. `--same-credentials` gives a cluster the project's credentials.
- **Why:** a project adds a provider once and a writer per cluster. A writer has credentials of its own unless the adopter asks otherwise.
- **Rejected:** one command for both files, and only better prompts in `secret new`.

### The driver names its settings and credentials

- **Decided (the maintainer, 2026-12-31):** the driver tells the CLI. The CLI has no table of driver keys.
- **Why:** it also covers a driver of one's own.
- **Rejected:** a table in the CLI, and key names typed by the adopter. The cost accepted is a new ADI operation and a release of all four drivers before v0.3.0.

### A driver's answer is settings and credential types

- **Decided (the maintainer, 2026-12-31):** `describe` answers `settings` and `credential_types`. A credential type has a name and the complete list of its fields, and every driver has at least one type.

  > The names credentials and credentialGroups don't make a lot of sense

  > what we are kinda talking about is config + credential types

  > Yes: settings and credential_types

- **Replaces** a list of shared credentials beside groups of the others. The cost is that a field several types have, such as Azure's `tenant_id`, is in each.

### A key has one of three data types

- **Decided (the maintainer, 2026-12-31):** settings and credential fields have a `data_type`, in place of a setting's `kind` and a field's `multiline`.

  > data_type: string|number|multiline-text. Use it for fields as well instead of the multiline true|false

- **Rejected:** a word of the driver's own for anything else. The cost is that a driver can't describe a list, a nested setting or a yes-or-no one.

### Credentials come from a hidden prompt, a file or stdin

- **Decided (the maintainer, 2026-12-31):** a hidden prompt in a terminal, a path, or `-` for stdin. The command warns to delete a file it was given. autark8s itself writes no plain file.

  > We can't only prompt for credentials in terminals, we must also be able to accept a file with the credentials as well

- **It replaces** "no credential is in a plain file" of #2082, for a file the adopter makes.
- **Rejected:** environment variables.

### The commands replace the files they write

- **Decided (the maintainer, 2026-12-31):** the project's credentials file and a cluster's writer file are generated. Running the command replaces one that exists, also one made by hand, and the preview says so.

  > even if was made by hand, running the commands overwrites

- **Rejected:** refusing a file that exists.
- **One refusal stays:** a file that a provider of another name uses, since replacing it would break that provider.

### `dns provider add` replaces a provider that exists

- **Decided (the maintainer, 2026-12-31):** it replaces the provider, settings and credentials, shown in the preview.
- **All settings and credentials are given again.** An optional one left out is dropped.
- **A credentials file of another name stays in the project, unused,** and the command says so in one line.

### No command for ACME issuers

- **Decided (the maintainer, 2026-12-31):** [#1676](https://github.com/a-h-i/autark8s/issues/1676) keeps it.

### Comments are kept as the shared YAML layer keeps them

- **Decided (the maintainer, 2026-12-30):** formatting and comments are not promised ([the decision](../cli-project-rules/decisions.md#formatting-and-comments-are-not-promised)). Entries that are not the command's are always kept.

## Calls made without the maintainer

1. **The command is `autark8s dns infra set`,** after the setting it writes.
2. **The driver lists more than one type of credential.** Route 53 takes a key or a role, and Azure a secret or a token file, so "required or optional" alone can't say what to ask for.
3. **mise edits `mise.toml`,** by `mise config set`. The facade and the YAML layer hold YAML only, and mise keeps the comments.
4. **The pin is the driver's newest release,** written as `<major>.<minor>`. So the CLI holds no driver version either.
5. **A project without `mise.lock` is refused,** with `autark8s doctor --fix` as the way out. Locking the driver alone would make a lock that lacks every other tool, and `doctor` would take it for a whole one.
6. **`--same-credentials` always warns that it copies values only,** and does not refuse. The CLI can't tell which credential names a file: Google's does so inside its JSON.
7. **The writer comes before the provider command.** It is smaller, and it brings the credentials input without the pin and its undo.
8. **No type's fields, required or optional, contain all the required fields of another type.** A given credential is of the type whose required fields are all there, and without this rule one could fit two. Refusing only equal sets of required fields leaves that open. The conformance test checks it.
9. **A credential field is never a `number`.** Credentials are kept as strings, in a Kubernetes Secret and in a flat sops file, and `Provider.credentials` holds only strings.
