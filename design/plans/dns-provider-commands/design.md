# DNS providers by command

Status: approved 2026-12-31

What is wanted and why is in [#2082](https://github.com/a-h-i/autark8s/issues/2082). What was decided is in [decisions](decisions.md), and what the plan rests on in [findings](findings.md).

## Goals

- An adopter types commands to get from a project with no DNS to a cluster that writes its names.
- The driver is the one home of its key names. A driver of one's own gets the same commands.
- A wrong key name or a missing value is refused when it is typed, not at the next sync.
- No credential is in an argument, in output or in a file autark8s writes in clear.

## The commands

```sh
# The project's domain, and the provider that serves it
autark8s dns infra set --zone infra.example.com --provider main

# A provider: settings, pin, lock and dns/main.sops.yaml
autark8s dns provider add main --driver rfc2136 --setting server=198.51.100.1 --setting port=10053
autark8s dns provider add main --driver azure --setting subscription_id=… --setting resource_group=dns --credentials credentials.yaml
<a secret tool> | autark8s dns provider add main --driver route53 --credentials -

# A cluster's writer: kubernetes/demo/controllers/dns-main.sops.yaml
autark8s cluster dns-writer add demo main
autark8s cluster dns-writer add demo main --same-credentials
```

The tutorial's order is `dns provider add`, `dns infra set --provider`, `cluster dns-writer add`, `cluster sync`.

- **`--credentials` takes one mapping of names to values,** YAML or JSON, from a path or from `-`. After it has used a path, the command warns to delete the file.
- **`--setting` takes only the settings the driver declares.** A credential's name there is refused, without its value.
- **In a terminal it asks for what is missing.** No credential is ever shown, whatever it holds.
- **Without a terminal it names everything that is missing** and writes nothing.
- **`--same-credentials` decrypts the project's file,** so it needs an admin's age key. It can't be given with `--credentials`. It copies values only, and always says so: a credential that names a file, such as `web_identity_token_file`, or a Google configuration that does, brings no file to the cluster.

**A value of several lines,** such as Google's `credentials_json`, is the exact text of the key file, its line ends included:

```sh
# On stdin. With `--credentials <path>`, the file holds the same mapping.
yq -n -o json '{"credentials_json": load_str("key.json")}' |
  autark8s dns provider add main --driver google --setting project_id=example --credentials -

# At the prompt, which asks for the path of key.json, reads it as it is, and warns to delete it
autark8s dns provider add main --driver google --setting project_id=example
```

## Architecture

```mermaid
flowchart LR
  cmd["the commands<br/>flags, prompts, files, stdin"]
  mise["mise<br/>mise.toml, mise.lock, install"]
  driver["autark8s-dns-&lt;driver&gt;<br/>describe"]
  model["the facade: Settings<br/>autark8s.yaml"]
  secrets["secrets<br/>sops, from memory"]
  files["dns/&lt;provider&gt;.sops.yaml<br/>a cluster's dns-&lt;provider&gt;.sops.yaml"]
  cmd -->|"1 pin, lock, install"| mise
  mise --> driver
  cmd -->|"2 which names?"| driver
  cmd -->|"3 ask, check, encrypt"| secrets --> files
  cmd -->|"4 save, last"| model
```

### `describe`, ADI 1.2

`autark8s-dns-<driver> describe </dev/null` lists what the driver takes. Its request is empty: it needs no settings and no credentials, and reaches no provider. The answer has two parts, never mixed:

- **`settings`:** each with its `name`, its `data_type` (`string`, `number` or `multiline-text`), whether it is `required`, and a line of `help`. They are flat, and go to `autark8s.yaml` in clear.
- **`credential_types`,** in JSON `credentialTypes`: at least one, in the order to offer them. Each has a short `name` for a person and its `fields`, all that one credential of that type holds. A field has its `name`, whether it is `required`, whether it can be `multiline`, and a line of `help`. Fields are always strings, so they have no data type, and always secret. One that several types have is in each.

| Driver  | Settings                             | Credential types, and their fields                                                                                          |
| ------- | ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------- |
| route53 | `region`, optional                   | access key: `access_key_id`, `secret_access_key`; role: `role_arn`, `web_identity_token_file`                               |
| azure   | `subscription_id`, `resource_group`  | client secret: `tenant_id`, `client_id`, `client_secret`; federated token: `tenant_id`, `client_id`, `federated_token_file` |
| google  | `project_id`                         | service account or external account JSON: `credentials_json`, multiline                                                     |
| rfc2136 | `server`; `port`, a number, optional | TSIG key: `tsig_key_name`, `tsig_secret`; `tsig_algorithm`, optional                                                        |

- **The input chooses the type:** the one whose required fields are all there. No type's fields, required or optional, contain all the required fields of another, so a credential of one type never fits a second. One that fits several is refused, and so is a field that its type does not have.
- **When no type is whole,** the prompt completes the first type that has every field given, or without a terminal the command names what that type lacks. With none given, the prompt offers the types by name, in the driver's order.
- **An optional value that is not given is left out,** so the driver's default holds. What a value means stays the driver's to judge.
- **The data types of a setting are a closed set.** In JSON the name is `dataType`. A nested setting or a yes-or-no one can't be described. The command refuses an answer with any other data type and points to the by-hand page. It never guesses one.
- **It is an operation every driver of 1.2 has,** not a capability. The baseline callers ask for stays 1.0, so older drivers go on working in `cluster sync` and in clusters. A driver advertises 1.0, 1.1 and 1.2; one built on the new SDK without a description leaves out 1.2.
- **A driver too old to answer is refused, with no fallback.** The command reads `version` first, and calls neither `describe` on such a driver nor `capabilities` before the settings are whole. The message gives the driver and its version, says that it can't name its settings and credentials, and says to pin a version that speaks ADI 1.2 in `mise.toml`, then `mise lock` and `mise install`. The by-hand way in [DNS](../../../docs/project/dns.md#the-drivers-and-their-credentials) still works.

### `dns provider add`, in order

1. **Refuse what can be refused without the driver:** a provider of another name has `dns/<name>.sops.yaml` as its credentials file, a bad name, no `mise.lock`, a credentials file that can't be opened.
2. **Pin, lock and install the driver.**
3. **Ask the driver, check the settings, then read or prompt for the credentials.**
4. **Show what will be written and ask, then write** the encrypted file, then `autark8s.yaml`, which makes the provider count.

**When it does not get to the end:**

- **An abort or a failure before the credentials file is written** puts `mise.toml` and `mise.lock` back, each only if it is still as the command wrote it. One that changed since is left, and named. Ctrl-C at a prompt is such an abort. The driver stays installed in mise's own folder, where nothing uses it.
- **After that nothing is undone.** The command says to run it again.

**The files are generated, so each run writes them:**

- **`dns/<name>.sops.yaml` is replaced when it exists,** whoever made it. The preview says so in one line: `replaces dns/<name>.sops.yaml`.
- **A provider that is in `autark8s.yaml` is replaced too:** its driver, settings and credentials become what this run was given, and the preview shows the change. An optional setting or credential left out is dropped. If its credentials file had another name, that file stays, unused, and the command says so in one line.
- **A pin for the driver that is in `mise.toml` is kept as it is,** and is locked and installed again. `mise.toml` is replaced in one step, so a killed run leaves a whole pin or none.

### What a credential never does

- **It is in no message.** An unknown key in a file or on stdin is refused without the key, since a pasted value can parse as one, and without the parser's words. The message lists the names the driver takes.
- **It is on disk only encrypted.** After sops has run, and before the file is written, the command requires each credential at its place in the file, at the top or under `stringData`, to be there, encrypted, and not the value that was given. A rule in `.sops.yaml` that would leave one readable is refused.
- **It is in no tool's error.** What sops prints is not shown: the command says that it failed, for which file, and where the rules are. mise runs before any credential is read, so its own words can be shown.

### The pin

- **A built-in driver's pin follows from its name,** `<driver>`:
  - the alias `autark8s-dns-<driver>` is the repository autark8s itself is pinned from;
  - `version_prefix` is `adi/drivers/<driver>/v`, and `matching_regex` is `^autark8s-dns-<driver>-`;
  - `version` is the newest release's `<major>.<minor>`, as `mise latest` gives it. `mise.lock` holds the exact one.
- **A pin that is there already is used as it is,** never raised.
- **A driver of one's own** is pinned by the adopter first, in whatever way mise can install it, and is given with `--image`, which the settings require for it. The command finds it on the project's `PATH`, says which file that is, since a `PATH` does not prove a pin, leaves `mise.toml` alone, and goes on from step 3. Without the driver or the image, it says which is missing.
- **Built-in** means the names whose images the platform publishes, the list the CLI has already.

## Iterations

| #   | Iteration                 | Size   | After | Can run beside |
| --- | ------------------------- | ------ | ----- | -------------- |
| 1   | `dns infra set`           | small  |       | 2              |
| 2   | A driver describes itself | medium |       | 1              |
| 3   | `cluster dns-writer add`  | medium | 2     | 1              |
| 4   | `dns provider add`        | large  | 3     | 1              |

**The whole is large,** not the medium that was estimated: four pull requests over the ADI schema, four drivers and the CLI, and four driver releases before v0.3.0. Iteration 4 is large because it joins the pin, the lock, the driver and two writes; it stays one, since a part of it is no use alone. 3 and 4 share the credentials input, so they are not built side by side. 3 can start on 2's branch, as a stack.

### 1. `dns infra set`

- **Outcome:** the project's domain and its provider are set by a command, which `autark8s init` names in place of the hand edit.
- **Holds:** the command and the facade's change to `dns.infra`. A flag left out keeps its value. It shows the change and asks, and names the clusters to sync.
- **Shown by:** [its scenarios](iterations/1-dns-infra-set-scenarios.md).
- **Watch:**
  - It derives no cluster files; `cluster sync` does. A cluster with a `dns.tf` is still refused by sync, which says what to do.
  - It checks every cluster of the project before it asks. A new provider must not leave a `dns.writers` entry for a provider the cluster then writes to nowhere, which sync refuses (`cli/internal/dns/want.go:104`). An app zone at the old provider keeps the entry valid.

### 2. A driver describes itself

- **Outcome:** anyone can ask a driver what it takes: `autark8s-dns-azure describe </dev/null`.
- **Holds:** the operation in the schema, the SDK, the conformance test and the four drivers, with a release note for each driver.
- **Shown by:** each driver's answer, beside [the reference](../../../docs/project/dns.md#built-in-driver-reference).
- **Watch:** a key the driver reads and a key it describes must not drift apart. The conformance test fails a driver whose test account uses a name it does not describe, or lacks one it calls required. It sees one account, so each driver's own tests cover its other credential type and its defaults.

### 3. `cluster dns-writer add`

- **Outcome:** a cluster gets its writer's credentials without key names, a path or a Secret's name to type.
- **Holds:** the command, the credentials input (hidden prompt, file, stdin), `--same-credentials`, and the refusal of a driver too old to answer.
- **Shown by:** `cluster sync --files-only` lists the new file and writes the cluster's external-dns, for a cluster that writes a zone at that provider.
- **Watch:**
  - The writer file is generated too: it is replaced when it exists, whoever made it, and the preview says `replaces <path>`.
  - What [a credential never does](#what-a-credential-never-does) is built here, for both commands.
  - `dns.writers` is needed only when sync is to grant the writer its zones. A writer that has its rights already goes without, and a Route 53 role must, since it can't take a grant. The command says this and leaves the entry to the adopter.

### 4. `dns provider add`

- **Outcome:** a project gets a provider with one command. With 1 and 3, the tutorial's reader edits no file for the provider.
- **Holds:** the command, the pin, the undo, a driver of one's own, and `docs/project/dns.md` rewritten around the three commands.
- **Shown by:** the four commands of the tutorial's order, on a new project.
- **Watch:** `mise config set` needs `--file mise.toml`, or it may write an environment's own file. The environment read before the install does not have the driver on its `PATH`. A test can't rely on the driver being absent: a contributor's machine may have one.

**Left out:** listing and removing a provider or a writer, app zones, `dns.writers`, and raising a driver's pin in `autark8s update`. Each is designed when someone needs it. The tutorial's reader still edits the ACME issuer by hand (#1676).

## Releases before v0.3.0

| Driver  | From  | To    |
| ------- | ----- | ----- |
| azure   | 0.2.0 | 0.3.0 |
| google  | 0.2.0 | 0.3.0 |
| route53 | 0.2.0 | 0.3.0 |
| rfc2136 | 0.1.0 | 0.2.0 |

1. **Iteration 2 is merged to `main`.**
2. **The four notes are prepared and merged,** with `scripts/prepare-adi-release` for each. One pull request can hold them, so that all four tags are on one commit.
3. **Each driver's `adi-live-<driver>` run on that commit is green.** The merge starts them.
4. **Owner only: four signed tags,** `adi/drivers/<driver>/vX.Y.Z`, made and pushed. The one signing key in `.github/release-signing-keys/` is the maintainer's. `adi-release.yaml` publishes each.
5. **A day passes.** mise does not take a younger release, so until then `dns provider add` would pin the old driver and refuse it.
6. **The reference project's Route 53 pin and its lock are raised,** and the walk of iteration 4 runs on the published drivers.
7. **Iterations 1, 3 and 4 are on `main`,** and v0.3.0 is cut from it. **Owner only:** the v0.3.0 tag.

**Also the owner's:** the yes to this plan and to each iteration's scenarios, and the merge of each iteration, or the approval for an agent to merge it.

## Proof

- **Unit tests** of what is newly computed: the pin from a name, a setting's type from the description, and which credential type was given and what it lacks. The Google key gives the same string from a file, stdin and the prompt, line ends included.
- **Credentials, with the real sops:** a rule that leaves a credential readable is refused, also when the value starts with `ENC[`. A value pasted as a key, broken YAML and a failing sops print none of the input.
- **The versions:** the SDK's test asks for 1.0, 1.1 and 1.2 (`adi/sdk/transports_test.go:258`), and a driver of 1.1 is never sent `describe`.
- **`cluster dns-writer add`:** a writer file that exists is replaced, and the preview names it.
- **The conformance test** covers `describe` for every driver, on the fakes and in the live workflows.
- **On a real server, locally:** `adi/drivers/rfc2136/live-bind` runs the rfc2136 driver against BIND in a container.
- **In rootless podman, with the real mise and sops:** iteration 3 with a driver built from the checkout. Iteration 4 needs GitHub for the published driver, so its walk is run by hand and recorded.
- **Iteration 4, offline in CI:** the real sops, the suite's fake driver (`cli/internal/dns/dnstest`), and a fake mise only for what needs the network: `latest`, `lock` and `install`. It covers:
  - a `PATH` read before the install, a pin that was there, and no `mise.lock`;
  - a cancel at the prompt, with the two mise files unchanged and with one edited meanwhile;
  - a run after a failed final save, which succeeds and keeps the pin;
  - a provider that exists, with other settings and credentials: both are replaced, and the preview shows it;
  - a credentials file that another provider names, which is refused and left as it was;
  - a driver of one's own, without the driver and without `--image`.
- **On the dev platform:** the end-to-end cluster stage makes its writer file with `cluster dns-writer add` in place of its own steps, and the cluster writes a name.
- **Nothing runs against a real provider by hand.** Only the drivers' existing live workflows reach one, in their sandbox accounts.

## Left to the builder

- How a driver in Go states its fields: beside the struct it decodes, or from the struct's tags.
- The words of the prompts and the messages, but for what this page says they hold.
