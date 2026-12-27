Status: approved 2026-12-27

# Host names: scenarios

Iteration 3 of [the plan](../design.md#iterations). What it rests on is in [the findings](../findings.md#a-host-is-a-file-in-topologyhosts).

**The commands that take one host:** `host passphrase`, `host pull`, `host prove mirror`, `hetzner host status`, `hetzner host rescue` and `hetzner host reset`.

**The commands that take several:** `host install`, `host configure`, `host update`, `host reboot`, `host wipe` and `host unlock`.

## Scenarios

**Tab offers the project's hosts**

- **Given** a project with the hosts `atlas` and `borealis`
- **When** I press Tab where one of these commands takes a host
- **Then** I am offered `atlas` and `borealis`
- **Level:** a unit test of the new list of hosts, and a test of the built command that [finds the commands itself](#a-host-command-without-completion-fails-the-test)

**Tab offers no host twice**

- **Given** the same project, and `autark8s host configure atlas` typed
- **When** I press Tab for the next host
- **Then** I am offered `borealis` only
- **Level:** a unit test of the completion package

**After `--`, Tab offers no names, in any command**

- **Given** `autark8s host configure atlas --` typed, where the arguments of `ansible-playbook` begin
- **When** I press Tab
- **Then** I am offered no hosts, and the shell completes file names, as it does there today
- **Level:** the existing test of the built command, with one line for a host command and one for `cluster tofu --`, which offers clusters today

## A host command without completion fails the test

As for clusters, the test of the built command takes its commands from the command tree, not from a list. It presses Tab in every command under `host` and `hetzner host` that accepts an argument, and each must offer the hosts.

- **A new command there fails** until it completes hosts, or is named in the test as an exception. `host add`, which takes a new name, is the only exception today.
- **What it accepts decides, not its usage line.** The usage says `<host>`, `<name>` or `<ip|name>` for the same thing.
- **The twelve commands above must be among those found,** so that one can't drop out of the test unseen.
- **It does not catch** a command that takes a host elsewhere in the tree. There is none today.

## How they are shown

- **No new test file:** `cli/autark8s/main_test.go`, `cli/autark8s/cmd/completion/completion_test.go` and `cli/internal/topology/topology_test.go` each grow. The host commands join the test for clusters in the first. The `--` is only visible to the built command, so no unit test shows that scenario.
- **No separate acceptance test.** Each outcome fits in a line, and review reads the builder's tests against the scenarios.
- **No stub, container or live run is added:** nothing new talks to a tool or a host.
- **At acceptance:** Tab after `autark8s host configure`, after one host, and after `--`, in a project.

## Not covered

- **What iteration 1 built and its test holds:** finding the project, silence outside one, and that Tab runs no tool. The host commands use the same code.
- **A server at Hetzner that is no host yet.** `hetzner host rescue` and `reset` also take its IPv4 address. Only Robot knows it, behind a secret and the network, so you type it.
- **A host the command then refuses,** such as one that is not at Hetzner in a `hetzner host` command. [Tab offers every host](../decisions.md#the-hetzner-host-commands-offer-every-host), and the command says what is wrong, as today.
- **`host add`:** it takes a new name, so it gets no completion.
- **Hosts as a flag's value,** such as `--host`: [iteration 5](../design.md#iterations).
