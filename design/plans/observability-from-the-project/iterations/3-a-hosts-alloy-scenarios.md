Status: approved 2026-12-27

# A host's Alloy follows the same fact

Iteration 3 of [the plan](../design.md#3-a-hosts-alloy-follows-the-same-fact). It closes [#1040](https://github.com/a-h-i/autark8s/issues/1040).

- **★ marks the critical path:** four scenarios to read one by one. They hold what the outcome is, and what a person's hosts could lose.
- **"The password"** is `alloy_ingest_password` in `ansible/inventory/group_vars/hosts.sops.yaml`. **"The ingest"** is `observability.ingest` in `autark8s.yaml`.
- **"Alloy is off"** means that its package is installed at the release's version, and its service is neither running nor enabled, after a reboot too.

## Scenarios

### A. Setting up a host

**1 ★ A first host needs no monitoring password**

- **Given** a project that states no ingest, and a freshly installed host
- **When** I run `autark8s host configure <host>` and say yes
- **Then** the host is set up to run VMs, no password was asked for, and Alloy is off, with no configuration of ours and no access to the audit log
- **And** a second run reports `changed=0`, and a run after `trust.roots` changed leaves Alloy off
- **And** all of this is the same when the project has a password from before: it is unused, and nothing refuses it

**2 ★ I state an ingest later**

- **Given** that host, in a project without a password
- **When** I state an ingest with `autark8s observability set`, make the password, and run `autark8s host configure <host>` and say yes
- **Then** the host's Alloy runs, is enabled, and sends to the stated ingest with that password
- **And** `observability set` had named what was left to do: the password to make, and the hosts to configure

**3 `host add` names the password only when it is needed**

- **Given** a project as below
- **When** I add a host to it with `autark8s host add`
- **Then** the steps it prints are as below

| The project                           | The steps                                   |
| ------------------------------------- | ------------------------------------------- |
| states no ingest                      | say nothing of a password                   |
| states an ingest, and has no password | name the password's file and how to make it |

**4 An ingest without the password**

- **Given** a project that states an ingest and has no password
- **When** I run a host command
- **Then** it does as below

| I run                                                    | It                                                                                                                          |
| -------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `host install`, `host configure`                         | fails before the dry run, changes no host, replaces no passphrase, and names the password's file and how to make it by hand |
| `host update`, `host unlock`, `host reboot`, `host wipe` | works as before                                                                                                             |

### B. Dropping the ingest

**5 ★ A host stops sending once it is configured again**

- **Given** a project with an ingest and the password, and a host that sends
- **When** I run `autark8s observability unset` and say yes
- **Then** it says that the hosts go on sending until they are configured again, and names the command
- **And** the dry run of `autark8s host configure <host>` shows that Alloy would be stopped
- **And** after my yes, Alloy is off, and the host's VMs ran on
- **And** stating the ingest again and configuring the host brings its Alloy back, with the password that is still in the project

**6 `host update` restarts a running Alloy, and starts none**

- **Given** a host whose Alloy is as below, at an older version than the release names
- **When** I run `autark8s host update <host>` and say yes
- **Then** its Alloy is at the release's version, and is as below: one that runs was restarted and runs the new version, and one that is off was not started

| Its Alloy | The project                                                        | After the update |
| --------- | ------------------------------------------------------------------ | ---------------- |
| is off    | states no ingest                                                   | is off           |
| is off    | has since stated an ingest, and the host waits for its configure   | is off           |
| runs      | states an ingest                                                   | runs             |
| runs      | has since dropped its ingest, and the host waits for its configure | runs             |

### C. Those who send today

**7 The hosts' own address has no effect**

- **Given** a project with an ingest and the password, whose hosts' file still has `alloy_ingest_url_unencrypted` with another address
- **When** I run `autark8s host configure <host>` and say yes
- **Then** the host sends to the stated ingest, and the command runs as if the key were not there

**8 ★ A project with an ingest and a password sees no change**

- **Given** a host set up with v0.2, in a project that states its ingest and has the password, and whose hosts' file has no address of its own, or the same one
- **When** I take the release and run `autark8s host configure <host>`
- **Then** nothing about the host's Alloy differs because of this change: not its address, its password, what it collects or its access to the audit log

## Not covered, and why

- **Removing Alloy's package from a host:** out of the plan's scope.
- **A command that makes the password,** its hash in the ingest, and its Alertmanager route: iteration 4.
- **What a host's Alloy collects, and its trust in a private CA:** unchanged, and tested today.
- **An inventory of a person's own** (`ANSIBLE_INVENTORY`): it gives the address, or the host's Alloy stays off. The builder's tests hold that, and the page says so.
- **The words of each message:** the builder's. A scenario fixes what a message must name.
- **The pages** (quickstart without its password step, hosts, observability, the ingest, settings, install a host, update a host, the command reference, the release note): review reads them against these scenarios. The release note names three breaking changes: the hosts' own address is gone, so is the fallback address, and a host in a project with no ingest stops sending at its next `host configure`.

## Choices the maintainer approved with the scenarios

1. **A host that sends, in a project that has dropped its ingest (scenario 5).** `host configure` stops and disables its Alloy.
   - **For it:** a host's Alloy then follows from the project alone, not from what ran there before, and one command stops the sending.
   - **The alternative:** leave a running Alloy alone. No host falls silent by a configure run for another reason, but the project then says "no ingest" while its hosts send, until someone stops each by hand.
   - **The dry run shows it first.**
2. **What stays on that host.** Alloy's configuration, the password in it or beside it, and the audit log's access were put there before. They stay, as nothing reads them while Alloy is off, and the page says so. **Rejected:** take them off, so that no unused password is left on a host; it costs a removal path to build and test.
3. **`host update` between a change of the ingest and the next configure (scenario 6).** An update restarts Alloy when its version changed, as today, so a running one runs the new version. It restarts only an Alloy that runs, and only `host configure` turns Alloy on or off.

**Where the plan disagrees with itself:** [the quickstart plan](../../quickstart-first-cluster/design.md) has `host add` make the password when the project has none. With no ingest that password is unused, so the line should go, or wait for iteration 4.

## What no test can show

- **That a real host is set up whole with its Alloy off, and sends later.** The dev platform's `init` stage follows the quickstart, and today makes the password before the install. The build takes that out, configures the fresh host with no ingest, and looks at Alloy's package and service, after a reboot too. Once the stage has stated its ingest, it makes the password, configures again, and looks at the running Alloy and its address. Then it drops the ingest and configures once more.
- **That telemetry arrives, or stops arriving:** the ingest that stage states does not exist. Looked at in the maintainer's own project, after the release, or on the dev platform once its stage has an ingest that answers; that needs the private CA and trusted roots work, which is under way apart from this plan.
- **That a host set up with v0.2 goes on sending across the release:** the same place, with `host configure`'s dry run read first.
- **That the messages are clear:** read at acceptance.

## Shown at acceptance

- The live run above: each `host configure`, and the state of Alloy's service after it.
- What `host add` prints in a project with no ingest, and in one with an ingest and no password.
- The refusal of `host configure` in a project with an ingest and no password.
- `autark8s observability unset`: what it prints, and the dry run of `host configure` after it.
- The quickstart from its first step to a configured host, with no password step.
