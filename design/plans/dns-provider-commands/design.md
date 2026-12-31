# DNS providers by command

Status: draft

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
autark8s dns provider add main --driver google --setting project_id=example --credentials credentials.yaml
<a secret tool> | autark8s dns provider add main --driver route53 --credentials -

# A cluster's writer: kubernetes/demo/controllers/dns-main.sops.yaml
autark8s cluster dns-writer add demo main
autark8s cluster dns-writer add demo main --same-credentials
```

The tutorial's order is `dns provider add`, `dns infra set --provider`, `cluster dns-writer add`, `cluster sync`.

- **`--credentials` takes one mapping of names to values,** YAML or JSON, from a path or from `-`. After it has used a path, the command warns to delete the file.
- **In a terminal it asks for what is missing.** A secret value is not shown. A value of several lines, such as Google's key, is asked for as the path of its file, with the same warning.
- **Without a terminal it names everything that is missing** and writes nothing.
- **`--same-credentials` decrypts the project's file,** so it needs an admin's age key. It can't be given with `--credentials`.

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

`autark8s-dns-<driver> describe` lists the driver's settings and credentials. Its request is empty: it needs no settings and no credentials, and reaches no provider. Each field has:

| Field       | Says                                                                                                         |
| ----------- | ------------------------------------------------------------------------------------------------------------ |
| `name`      | The key, such as `tsig_secret`                                                                               |
| `kind`      | `text` or `number`; a caller takes another one for text                                                      |
| `required`  | Whether it must be given; with a `way`, whether that way needs it                                            |
| `secret`    | Whether a prompt hides it                                                                                    |
| `multiline` | Whether the value can have several lines                                                                     |
| `help`      | One line for the person who is asked                                                                         |
| `way`       | The way of signing in it belongs to, such as `key` or `role`; empty when every way needs it, or there is one |

- **Exactly one way is given, whole.** A prompt asks for the first way the driver lists; another one is given with `--credentials`.
- **It is an operation every driver of 1.2 has,** not a capability. The baseline callers ask for stays 1.0, so older drivers go on working in `cluster sync` and in clusters.
- **A driver too old to answer is refused, with no fallback:** the message gives the driver and its version, says that it can't name its settings and credentials, and says to pin a version that speaks ADI 1.2 in `mise.toml`, then `mise lock` and `mise install`. The by-hand way in [DNS](../../../docs/project/dns.md#the-drivers-and-their-credentials) still works.

### `dns provider add`, in order

1. **Refuse what can be refused without the driver:** the provider or its credentials file exists, a bad name, no `mise.lock`, a credentials file that can't be read.
2. **Pin, lock and install the driver.**
3. **Ask the driver, check the settings, then prompt.**
4. **Write** the encrypted file, then `autark8s.yaml`, which makes the provider count.

**An abort or a failure in steps 2 to 4 puts `mise.toml` and `mise.lock` back** as they were, and removes the encrypted file if this run made it. The driver stays installed in mise's own folder, where nothing uses it. Ctrl-C at a prompt is such an abort. After a kill or a power cut the pin stays, and running the command again finds it and goes on.

### The pin

- **A built-in driver's pin follows from its name,** `<driver>`:
  - the alias `autark8s-dns-<driver>` is the repository autark8s itself is pinned from;
  - `version_prefix` is `adi/drivers/<driver>/v`, and `matching_regex` is `^autark8s-dns-<driver>-`;
  - `version` is the newest release's `<major>.<minor>`, as `mise latest` gives it. `mise.lock` holds the exact one.
- **A pin that is there already is used as it is,** never raised.
- **A driver of one's own** is pinned by the adopter first, in whatever way mise can install it, and is given with `--image`, which the settings require for it. The command finds it on the project's `PATH`, leaves `mise.toml` alone, and goes on from step 3. Without either, it says which is missing.
- **Built-in** means the names whose images the platform publishes, the list the CLI has already.

## Iterations

| #   | Iteration                 | Size   | After | Can run beside |
| --- | ------------------------- | ------ | ----- | -------------- |
| 1   | `dns infra set`           | small  |       | 2              |
| 2   | A driver describes itself | medium |       | 1              |
| 3   | `cluster dns-writer add`  | medium | 2     | 1              |
| 4   | `dns provider add`        | medium | 3     | 1              |

**The whole is large,** not the medium that was estimated: four pull requests over the ADI schema, four drivers and the CLI, and four driver releases before v0.3.0. No iteration alone is above medium. 3 and 4 share the credentials input, so they are not built side by side. 3 can start on 2's branch, as a stack.

### 1. `dns infra set`

- **Outcome:** the project's domain and its provider are set by a command, which `autark8s init` names in place of the hand edit.
- **Holds:** the command and the facade's change to `dns.infra`. A flag left out keeps its value. It shows the change and asks, and names the clusters to sync.
- **Shown by:** [its scenarios](iterations/1-dns-infra-set-scenarios.md).
- **Watch:** it derives no cluster files; `cluster sync` does. A cluster with a `dns.tf` is still refused by sync, which says what to do.

### 2. A driver describes itself

- **Outcome:** anyone can ask a driver what it takes: `autark8s-dns-azure describe`.
- **Holds:** the operation in the schema, the SDK, the conformance test and the four drivers, with a release note for each driver.
- **Shown by:** each driver's answer, beside [the reference](../../../docs/project/dns.md#built-in-driver-reference).
- **Watch:** a key the driver reads and a key it describes must not drift apart. The conformance test fails a driver whose test account uses a name it does not describe, or lacks one it calls required.

### 3. `cluster dns-writer add`

- **Outcome:** a cluster gets its writer's credentials without key names, a path or a Secret's name to type.
- **Holds:** the command, the credentials input (hidden prompt, file, stdin), `--same-credentials`, and the refusal of a driver too old to answer.
- **Shown by:** `cluster sync --files-only` lists the new file and writes the cluster's external-dns.
- **Watch:**
  - No value in an error, also not in a parser's.
  - A provider whose driver can grant rights also needs `dns.writers` in the cluster's file, which stays an edit by hand. The command says so.

### 4. `dns provider add`

- **Outcome:** a project gets a provider with one command. With 1 and 3, the tutorial's reader edits no file for the provider.
- **Holds:** the command, the pin, the undo, a driver of one's own, and `docs/project/dns.md` rewritten around the three commands.
- **Shown by:** the four commands of the tutorial's order, on a new project.
- **Watch:** `mise config set` needs `--file mise.toml`, or it may write an environment's own file. The environment read before the install does not have the driver on its `PATH`. A test can't rely on the driver being absent: a contributor's machine may have one.

**Left out:** listing, changing and removing a provider or a writer, app zones, `dns.writers`, and raising a driver's pin in `autark8s update`. Each is designed when someone needs it. The tutorial's reader still edits the ACME issuer by hand (#1676).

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

- **Unit tests** of what is newly computed: the pin from a name, a setting's type from the description, which way was given and what it lacks, the mapping read from a file and from stdin, and what is put back after an abort at each step.
- **The conformance test** covers `describe` for every driver, on the fakes and in the live workflows.
- **On a real server, locally:** `adi/drivers/rfc2136/live-bind` runs the rfc2136 driver against BIND in a container.
- **In rootless podman, with the real mise and sops:** iteration 3 with a driver built from the checkout. Iteration 4 needs GitHub for the published driver, so its walk is run by hand and recorded, not in CI.
- **On the dev platform:** the end-to-end cluster stage makes its writer file with `cluster dns-writer add` in place of its own steps, and the cluster writes a name.
- **Nothing runs against a real provider by hand.** Only the drivers' existing live workflows reach one, in their sandbox accounts.

## Left to the builder

- How a driver in Go states its fields: beside the struct it decodes, or from the struct's tags.
- The words of the prompts and the messages, but for what this page says they hold.
