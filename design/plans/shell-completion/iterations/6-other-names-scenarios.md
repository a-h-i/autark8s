Status: approved 2026-12-28

# The other names: scenarios

Iteration 6 of [the plan](../design.md#iterations). What was decided about it is in [the decisions](../decisions.md#the-other-names).

## What Tab gives today

Every argument in the usage lines of the command tree, on `main` at `94829edf`: 45, in the 39 commands that take one. 28 are completed, seven are missing, and ten stay as they are. An argument that repeats counts once, and what follows `--` is another tool's and not counted.

| Argument                                          | Takes                         | Tab today  | This iteration |
| ------------------------------------------------- | ----------------------------- | ---------- | -------------- |
| `<cluster>` of 13 `cluster` commands              | a cluster                     | clusters   | –              |
| `<host>` of 13 `host` and `hetzner host` commands | a host                        | hosts      | –              |
| `cluster component add <component>`               | a component                   | components | –              |
| `doctor [repo\|admin]`                            | one of two words              | the words  | –              |
| `hetzner vswitch status <name>`                   | a vSwitch                     | file names | vSwitches      |
| `hetzner vswitch sync <name>`                     | a vSwitch                     | file names | vSwitches      |
| `hetzner vswitch delete <name>`                   | a vSwitch                     | file names | vSwitches      |
| `admin remove <name>`                             | an admin                      | file names | admins         |
| `tofu <root>`                                     | an OpenTofu root              | file names | roots          |
| `cluster signal add <signal>`, repeated           | a signal, of four             | file names | the signals    |
| `cluster signal remove <signal>`, repeated        | a signal, of four             | file names | the signals    |
| [Ten more](#the-arguments-that-stay-as-they-are)  | a new name, a path, free text | file names | nothing new    |

Of the seven, the runbooks and procedures use `hetzner vswitch status` and `sync` most.

## Scenarios

**Tab offers the vSwitches that the command would take**

- **Given** a project with the vSwitches `blue`, bound to Robot and with no cluster, `ingress`, bound and with clusters, and `spare`, with neither a `provider_id` nor a `vlan`
- **When** I press Tab after `autark8s hetzner vswitch status`, `sync` or `delete`
- **Then** `status` offers all three, `sync` offers `blue` and `ingress`, and `delete` offers `blue`
- **And** a vSwitch whose file is broken is not offered, and `delete` then offers none
- **Proof:** a unit test of the three lists, and one line for each command in the test of the built command

**Tab offers the project's admins**

- **Given** a project whose admins are `Ada` and `bob@example.org`
- **When** I press Tab after `autark8s admin remove`
- **Then** I am offered both
- **Proof:** a unit test of the list of admins, and one line in the test of the built command

**Tab offers the OpenTofu roots**

- **Given** a project with the roots `clusters/ci`, `dns` and `net/edge_1`, and a folder `tofu/modules/disk` with no `state.sops.yaml`
- **When** I press Tab after `autark8s tofu`
- **Then** I am offered the three roots as the command takes them, and not `modules/disk`
- **Proof:** a unit test of the list of roots, and one line in the test of the built command

**Tab offers the signals that the command would change**

- **Given** a cluster `ci` whose file lists `metrics` and `logs`
- **When** I press Tab after `autark8s cluster signal add ci`, or after `autark8s cluster signal remove ci`
- **Then** `add` offers `audit` and `traces`, and `remove` offers `metrics` and `logs`
- **And** a signal I have typed is not offered again, and a broken file offers nothing
- **Proof:** a unit test in the completion package

## What fits means

A name fits when the command would not turn it down from the vSwitch or cluster files, before it opens a secret or asks Robot. This is what the code checks today:

| Command                  | Offers                                                                                                                                                   |
| ------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `hetzner vswitch status` | every vSwitch whose file is valid                                                                                                                        |
| `hetzner vswitch sync`   | those of them with a `provider_id` or a `vlan`                                                                                                           |
| `hetzner vswitch delete` | those of them with a `provider_id` and no clusters, when every vSwitch file can be read and has its file's name, and no other has the same `provider_id` |
| `cluster signal add`     | the signals that `telemetry.signals` does not list: all four when the file has no list                                                                   |
| `cluster signal remove`  | the signals that it lists: none when the file has no list                                                                                                |

- **A valid vSwitch file** is one that `project.ReadSwitch` takes. It refuses, among others, a `name` that differs from the file's.
- **Tab does not ask Robot.** A vSwitch that Robot has cancelled, renamed or lost is still offered, and the command then refuses it.
- **Tab looks at the list of signals only.** The command also refuses a cluster whose own files list Alloy, a removal that the cluster's own additions to Alloy need, and a layout it can't edit. The signals are still offered there, and the command says why it refuses.
- **"Sends" means what the file lists,** also when the cluster lacks the credential or the project has no ingest.

## An argument without completion fails the test

Iteration 6 needs this test. The one of the built command covers the `cluster`, `host` and `hetzner host` commands and their first argument only, so it passes while the signals give file names.

- **It walks the whole command tree** and presses Tab at every argument of a command's usage line, up to `--`, with a word typed for each one before it. It is the counterpart of the test for flags.
- **It fails when Tab falls back to file names,** unless the test names the argument as an exception, with the reason.
- **It names ten exceptions,** [those below](#the-arguments-that-stay-as-they-are).
- **What it costs:** a new command that takes a new name or free text needs one more line in that list.
- **What it does not show:** that the names are of the right sort, which the scenarios do, or an argument that the usage line leaves out.

## For the builder

**The filter on names**

- **It stays one pattern for every kind,** in `offer`, and it is what keeps shell code out of Tab. It takes letters of both cases, digits, `-`, `_`, `.`, `@` and `/`, at any depth. A component's own text passes beside it, as today.
- **Recommended: refuse a leading hyphen.** `autark8s tofu -x` reads `-x` as a flag, so the name could not be used as offered.
- **Recommended: refuse a folder that is `.` or `..`, and an empty one,** as in `a/`, `/b` and `a//b`. No name here is written that way, and `..` leads out of the folder the name is looked up in.
- **One pattern does all of it,** when each part between slashes starts with a letter, a digit or `_`. It also leaves out `.x` and `a/-b`, which nothing needs:

  ```text
  ^[A-Za-z0-9_][A-Za-z0-9_.@-]*(/[A-Za-z0-9_][A-Za-z0-9_.@-]*)*$
  ```

- **`TestOnlyNamesTheSchemasAllowAreOffered` gets a new name and two changed cases:** `A` and `a/b/c` are offered now. All its other cases stay refused.
- **The test shows that every character outside the set drops the name.** It tries each printable ASCII character that is not in the set in the middle of a name, among them `$`, the backtick, the space, both quotes, `;`, `&`, `|`, parentheses, `<`, `>`, `*`, `?`, `~`, `!`, `#`, `=` and the backslash. It adds a tab, a line break in the middle and at the end, an escape character and a letter outside ASCII.

**The lists**

- **Tab and the command read one check.** What `sync` and `delete` refuse is written inside `hetzner.SyncSwitch` and `hetzner.DeleteSwitch` today. It moves to where both can call it, and the commands' messages and their order stay as they are.
- **The signals come from the list that `topology.CheckSignals` checks against,** less or only those of `Cluster.Signals`. The list is private to `cli/internal/topology` today.
- **`completion.Names` stops after its last kind,** so it does not fit a signal that repeats.
- **A cluster name is no typed signal.** A cluster may be called `logs`, and `logs` is still offered after it.
- **The search for roots skips folders that start with a dot.** `tofu init` fills `.terraform/` with copies of modules.

**The project model**

[Its section on completion](../../../the-project-model.md#the-shell-completes-a-projects-names) changes with this iteration:

- The filter is a set of characters and no longer what the schemas allow.
- Admins are read from `autark8s.yaml`, and vSwitches and signals from their files. Only clusters, hosts, components and roots are listed without opening one.
- Hosts and components are still offered whether they fit or not, and vSwitches and signals only when they do, with the reason from the decisions.

## How it is shown

By the unit tests and the lines above. No stub, fixture, container or live run: nothing here reaches a host or a cluster.

A throwaway build with the seven arguments showed that it can be done, with every vSwitch and signal offered. The walk failed for 17 arguments before it and for exactly the ten exceptions after it. In bash 5.3 with bash-completion, each command offered its names on a real Tab, and `bob@example.o` and `net/` were completed. zsh and fish were not tried.

The rules for what fits were tried apart: `ReadSwitch` and `CheckConflicts` on eight made-up projects gave the table above for vSwitches, and the pattern gave the cases above. The lists of signals that fit were read in the code and not built.

## Out of scope

- **vSwitches that only Robot knows.** `hetzner vswitch status` takes one too, but it needs a secret and the network.
- **File names after the last argument, and in a command that takes none.** Tab offers them today, as [the project model](../../../the-project-model.md#the-shell-completes-a-projects-names) says for a command with one name.
- **Hosts and components that don't fit** are still offered.
- **What the commands take, print and refuse.**
- **A choice from the list for a forgotten name:** iteration 7.

## The arguments that stay as they are

- **A new name:** `admin add <name>`, `cluster add <name>`, `cluster patch add [<name>]`, `host add <name>`, `vswitch add <name>`, and the keys of `secret new <key>`.
- **A path, where file names are right:** `init [directory]`, `secret new <path>`.
- **Free text:** `cluster prove public-reply <hostname>`, `repo set [url]`.
