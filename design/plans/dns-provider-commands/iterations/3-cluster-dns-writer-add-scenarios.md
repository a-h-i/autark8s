# `cluster dns-writer add`: scenarios

Status: draft

Iteration 3 of [the plan](../design.md#3-cluster-dns-writer-add). Each scenario has what it settles for an adopter. In all of them the project has the provider "main", and the cluster "demo" writes names there.

```text
Scenario: credentials typed at the prompt
  Given "demo" has no writer for "main"
  When the adopter adds one, types each credential the command asks for, and confirms
  Then "demo" has its writer's credentials, encrypted, nothing they typed was shown, and the next sync of "demo" sets up its DNS writer
```

**For the adopter:** a cluster gets its writer without a key name, a path or a Secret's name to look up.

```text
Scenario: a provider with two ways to sign in
  Given the driver of "main" takes a client secret or a federated token
  When the adopter picks the federated token at the prompt
  Then the command asks for what a federated token needs, and not for a client secret
```

**For the adopter:** on Azure and Route 53, they are asked only for what they have.

```text
Scenario: credentials from a file
  Given a file of the adopter's own that holds the writer's credentials
  When they add the writer with that file and confirm
  Then "demo" has those credentials, encrypted, and the command warns to delete the file, which is still there
```

**For the adopter:** credentials they already have in a file need no retyping, and they know a readable copy is left.

```text
Scenario: credentials from a secret tool, with no terminal
  Given a script that pipes the writer's credentials from a secret tool
  When it adds the writer, with the change confirmed on the command line
  Then "demo" has those credentials, encrypted, no question was asked, and no credential was in the output or in a readable file
```

**For the adopter:** a script or a password manager can do it, and leaves nothing to clean up.

```text
Scenario: a credential under a name the driver does not take
  Given a credentials file with one name misspelt
  When the adopter adds the writer with it
  Then the command refuses it, lists the names the driver takes, shows nothing of what the file holds, and the project is as it was
```

**For the adopter:** the mistake shows now, not as a writer that fails in the cluster, and the message is safe to paste into an issue.

```text
Scenario: a writer that is there already
  Given "demo" has a writer file for "main" that was made by hand
  When the adopter adds the writer again with new credentials
  Then the command says which file it replaces before it asks, and after a yes the file holds the new credentials only
```

**For the adopter:** a credential is changed with the same command, and they see what goes before it does.

```text
Scenario: the project's own credentials for a cluster
  Given an admin who can decrypt the project's credentials for "main"
  When they add the writer with the same credentials and confirm
  Then "demo" has the project's credentials, none was asked for or shown, and the command says that it copied values only, not a file that one of them names
```

**For the adopter:** a trial or a small project needs one credential, and it is used twice only when they ask for that.

```text
Scenario: a driver too old to say what it takes
  Given the project pins a release of the driver from before drivers could describe themselves
  When the adopter adds the writer
  Then the command refuses before it asks for a credential, names the driver and its version, says how to move to one that can, and the project is as it was
```

**For the adopter:** a project that pins a driver released before v0.3.0 meets this, and the message is the way out.

**Read one by one:** the prompt, the secret tool and the misspelt name. They hold the promise that no credential is shown or left readable.

## Open questions

Each is something an adopter sees and the plan does not settle. The first adds a scenario once it is answered.

1. **What does the command do for a cluster that writes no zone at the provider?** Sync ignores such a writer file without a word.
   - **Refuse, and say what to state first** (recommended): the adopter learns why nothing would happen, as sync does today for a `dns.writers` entry. The cost: the zone has to be stated before the writer.
   - **Write it and say that it is unused until then:** any order works. The cost: a credential in the cluster that nothing uses, and a line that is easy to miss.
2. **Does `--credentials -` need `--apply`?** The design's example has none, but by the rule of every command a run without a terminal is a dry run, and a pipe is no terminal.
   - **Yes, as everywhere** (recommended): one rule, and the design's examples gain `--apply`. The cost: whoever forgets it runs the secret tool twice.
   - **No, the pipe counts as the yes:** a shorter line. The cost: a writer file is replaced with nobody asked, and one command breaks the rule.
3. **When does the command speak of `dns.writers`?** The design has it say when the entry is needed. An RFC 2136 driver can't grant, and sync refuses the entry there.
   - **Only when the driver can grant and the cluster has no entry** (recommended): nobody is told to add what sync refuses. The cost: one more question to the driver, and for a Route 53 role the line still has to say to leave the entry out.
   - **Always:** fixed text. The cost: the tutorial's reader, on RFC 2136, reads advice that breaks their next sync if they follow it.

## Not covered here

- **Refusing a file that a provider of another name uses:** it can't happen to a writer file, since a provider's credentials are always in `dns/`. It is iteration 4's.
- **What exists and has tests:** a cluster or a provider the project does not have, a driver that is not installed, the question before a write, `--apply`, and what sync makes of a writer file.
- **What the builder's tests cover,** as [the design's proof](../design.md#proof) lists: a key file of several lines, a file with part of a credential or two types of it, broken YAML, a failing sops, and a sops rule that would leave a credential readable.
- **Whether the provider accepts the credentials:** the command reaches no provider. A wrong value shows in the cluster, as today.

## How they run

- **As Go tests of the command,** on a project in a temporary folder, with the real sops, a throwaway key and made-up values. They need no network. "Sets up its DNS writer" is `cluster sync --files-only`, which lists the file and writes the cluster's external-dns.
- **The suite's fake driver has to learn `describe` first,** with one and with two types of credential. As it is, it stands for the driver that is too old.
- **They wait for iteration 2** ([#2097](https://github.com/a-h-i/autark8s/pull/2097)). Its Azure and RFC 2136 drivers, built from the branch, answer `describe` with no network and no account.
- **What no test of the command shows:** that a real terminal does not echo what is typed. It is looked at in the walk in rootless podman, with a driver built from the checkout.
- **At acceptance:** that walk, and the dev platform's end-to-end stage, where the cluster writes a name with a writer made by this command.
