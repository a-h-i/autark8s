Status: draft

# The other names: scenarios

Iteration 6 of [the plan](../design.md#iterations). [Four questions](#open-questions) are open, and the scenarios are written as their recommendations have it.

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

**It is one iteration.** Seven arguments take four sorts of name, fewer than the ten flags of iteration 5. If it has to be smaller, `admin remove` goes first ([question 1](#1-names-that-the-filter-refuses-today)).

## Scenarios

**Tab offers the project's vSwitches**

- **Given** a project with the vSwitches `blue` and `ingress`
- **When** I press Tab after `autark8s hetzner vswitch status`, `sync` or `delete`
- **Then** I am offered `blue` and `ingress`
- **Proof:** the existing test of the built command, which finds the commands under `hetzner vswitch` as it does those under `host`, with `list` as its exception

**Tab offers the project's admins**

- **Given** a project whose admins are `Ada` and `bob@example.org`
- **When** I press Tab after `autark8s admin remove`
- **Then** I am offered both, and no name that `autark8s admin add` would refuse
- **Proof:** a unit test of the list of admins, and one line in the test of the built command

**Tab offers the OpenTofu roots**

- **Given** a project with the roots `clusters/ci`, `dns` and `net/edge_1`, and a folder `tofu/modules/disk` with no `state.sops.yaml`
- **When** I press Tab after `autark8s tofu`
- **Then** I am offered the three roots as the command takes them, and not `modules/disk`
- **Proof:** a unit test of the list of roots, and one line in the test of the built command

**Tab offers the signals after the cluster, and none twice**

- **Given** `autark8s cluster signal add ci` typed, or `remove` in place of `add`
- **When** I press Tab for the next argument, and again after `metrics`
- **Then** I am offered `metrics`, `logs`, `audit` and `traces`, and then the three that are left
- **Proof:** a unit test in the completion package

## An argument without completion fails the test

Iteration 6 needs this test. The one of the built command covers the `cluster`, `host` and `hetzner host` commands and their first argument only, so it passes while the signals give file names.

- **It walks the whole command tree** and presses Tab at every argument of a command's usage line, up to `--`, with a word typed for each one before it. It is the counterpart of the test for flags.
- **It fails when Tab falls back to file names,** unless the test names the argument as an exception, with the reason.
- **It names ten exceptions,** [those below](#the-arguments-that-stay-as-they-are).
- **What it costs:** a new command that takes a new name or free text needs one more line in that list.
- **What it does not show:** that the names are of the right sort, which the scenarios do, or an argument that the usage line leaves out.

## For the builder

- **The signals come from the list that `topology.CheckSignals` checks against.** It is private to `cli/internal/topology` today.
- **`completion.Names` stops after its last kind,** so it does not fit a signal that repeats.
- **A cluster name is no typed signal.** A cluster may be called `logs`, and `logs` is still offered after it.
- **The search for roots skips folders that start with a dot.** `tofu init` fills `.terraform/` with copies of modules.
- **Reading the admins opens `autark8s.yaml`.** A file that can't be read offers nothing.
- **[The project model](../../../the-project-model.md#the-shell-completes-a-projects-names) says that the kinds open no file,** and how names are filtered. Both change with this iteration.

## How it is shown

By the unit tests and the lines above. No stub, fixture, container or live run: nothing here reaches a host or a cluster.

A throwaway build with the seven arguments showed that it can be done. The walk failed for 17 arguments before it and for exactly the ten exceptions after it. In bash 5.3 with bash-completion, each command offered its names on a real Tab, and `bob@example.o` and `net/` were completed. zsh and fish were not tried.

## Open questions

### 1. Names that the filter refuses today

Tab offers a name only when it is lower-case letters, digits and hyphens, with one `/` at most, because the shell evaluates what it is offered. An admin may be `Ada` or `bob@example.org`, and a root's folder may be `net/edge_1` or deeper.

- **Recommended: admins and roots bring a rule of their own.** For admins it is the one `admin add` checks. For roots, each folder name has the same characters. None of them means anything to a shell. It costs a second pattern, which was a reason to leave out `host prove mirror --degraded`.
- **Keep the one filter.** Nothing to add, but Tab leaves out `Ada` without a word, and a missing name reads as an admin who is gone.
- **Leave out `admin remove`.** It is typed once when someone leaves, as `--degraded` is after a drive fails, and a wrong name already prints the list of admins. It costs an eleventh exception. Roots still need an answer.

### 2. Which folders are roots

- **Recommended: only a folder with a `state.sops.yaml`.** The [page on roots](../../../../docs/project/your-own-opentofu-roots.md) defines a root that way, and the command refuses any other. A new root is offered once it has the file. Tab walks the folders under `tofu/`.
- **Every folder under `tofu/`.** It needs no rule, and offers `clusters` and `modules`, which the command refuses.

`clusters/<cluster>` is offered either way, although `cluster tofu <cluster>` does the same.

### 3. Every vSwitch and signal, or only those that fit

`delete` refuses a vSwitch that has clusters or is not bound to Robot. `signal add` leaves a signal that the cluster sends already, and `signal remove` one that it does not send.

- **Recommended: every one.** Hosts and components work this way: a name means one thing in every command, and Tab opens no file for it. It costs an offer that the command then refuses or leaves alone. Neither does harm, and `delete` shows a preview first.
- **Only those that fit.** `signal remove ci` would show what `ci` sends. Tab then reads the vSwitch's or the cluster's file, and offers nothing when that file is broken.

### 4. `admin add <name>`

It takes a new name, or that of an admin who gets a second kind of key.

- **Recommended: an exception, as a new name.** Offering the admins would suggest that the name has to exist.
- **Offer the admins.** It helps someone who adds an age key later. It costs a list of the wrong names for every new admin.

## Out of scope

- **vSwitches that only Robot knows.** `hetzner vswitch status` takes one too, but it needs a secret and the network.
- **File names after the last argument, and in a command that takes none.** Tab offers them today, as [the project model](../../../the-project-model.md#the-shell-completes-a-projects-names) says for a command with one name.
- **What the commands take, print and refuse.**
- **A choice from the list for a forgotten name:** iteration 7.

## The arguments that stay as they are

- **A new name:** `admin add <name>`, `cluster add <name>`, `cluster patch add [<name>]`, `host add <name>`, `vswitch add <name>`, and the keys of `secret new <key>`.
- **A path, where file names are right:** `init [directory]`, `secret new <path>`.
- **Free text:** `cluster prove public-reply <hostname>`, `repo set [url]`.
