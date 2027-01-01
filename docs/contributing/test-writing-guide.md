# Test writing guide

How to write a test or a check in this repo, and why each rule is there. [testing.md](testing.md) says how the platform is tested, where the tests run, and what they can't prove.

## 1. What a test is for

A test is evidence for a claim about what our code does. It is judged by two questions: does it fail when the behaviour breaks, and does it stay green through a refactor that keeps the behaviour?

- **A test that has never failed proves nothing.** Write it first and watch it fail. One written afterwards is trusted once the code, or a copy of it, was broken and the test failed. Each failing fixture must trip its own precondition, not just any one.
- **Assert the reason.** A test that expects a failure also requires the message, or the rule that should fire. Otherwise it passes when the tool can't run at all. The `gitleaks` test requires the rule name `private-key` in the output.
- **Assert the whole result the test is about,** such as the full list of problems or steps, so that an extra or a missing item fails it. An error matched by one word passes for the wrong error.
- **Test behaviour, never structure.** No test asserts who imports what, and none greps or parses the source to check how it is written: such a test breaks on a refactor and passes on a fault. Holding files to a rule is the work of a check ([§8](#8-writing-a-check)).
- **The subject of a test is our code.**
  - None has a metric as its subject, neither a definition nor a value. The code around a recording call keeps its normal tests, and the `alert-rules` check holds the alert rules.
  - None only proves that a cascade or a key works in a store we don't implement. A test of our behaviour around one is fine.
  - None asserts what one cluster or app was configured to do, such as a cluster's default StorageClass. A test covers the platform's own machinery, in the general case. It may copy real topology files into its fixture to test generic behaviour.
- **Test each behaviour once, at the lowest layer that shows it.** A test exists to cover a behaviour, not to raise a count of tests or assertions. Testing a path again gives the illusion of safety, and slows every run and every later change. So does asserting a path, an output line or a file's content that nothing depends on. Code that composes other code is tested for the composition: `project.Init` for writing every file in `starterFiles` and walking `starter/dashboards`, and `starterFile.write` for how it writes each one.
- **A property is tested on each thing by itself,** not on two things expected to be equal. Two things can agree and both be wrong: `sgdisk --replicate` copies the boot code, so a drive that never had `grub2-install` run on it looks like its twin. `autark8s host prove mirror` reads each drive's own core image.
- **When a test finds a fault, fix the code.** Don't teach the test to accept it, as a VM test would by accepting a task that changes on the second run. An expectation that matches faulty output keeps the fault.
- **Review each fix round's diff for new behaviour.** A fix can break the rule it restores: accepting a disagreement between two mdadm listings, meant for a mirrored system, changed what a host with one system drive plans.
- **Coverage finds untested paths. It is not a target.** A line is covered by a test of what it does, not by a call made to reach it. Each `unit:<area>` task writes its report to `.cache/coverage/<area>.lcov`, and fails below the area's minimum in [scripts/coverage-minimums](../../scripts/coverage-minimums).

## 2. Which test to write

| Kind        | Proves                                             | Runs against                                                                                          |
| ----------- | -------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| Unit        | A part behaves as its interface says               | The part alone. What it calls runs for real or is replaced, as [§3](#3-fakes-and-shared-helpers) says |
| Integration | An assumption of ours about something else holds   | The real thing: a VM, a kind cluster, a provider's sandbox zone                                       |
| End-to-end  | An outcome works for an adopter, through the whole | A project's commands against the dev platform                                                         |

[testing.md](testing.md#1-the-approach) says which layer each part of the platform is tested at.

- **A change adds its test where the code's tests are:**

  | A change to                             | Adds or extends                                                                    |
  | --------------------------------------- | ---------------------------------------------------------------------------------- |
  | Go code                                 | The package's `*_test.go`, or a suite in `cli/tests/` ([§5](#5-go-tests))          |
  | A script                                | Its script test ([§4](#4-script-tests))                                            |
  | A filter plugin of the host collection  | `tests/unit/plugins/filter/test_<plugin>.py` ([§6](#6-python-unit-tests))          |
  | An action plugin of the host collection | Its interface test in `tests/unit/plugins/action/` ([§6](#6-python-unit-tests))    |
  | A module                                | An assertion in the module's `tests/*.tftest.hcl` ([§7](#7-opentofu-module-tests)) |
  | A check                                 | Its file and its two fixtures ([§8](#8-writing-a-check))                           |

- **Tests are in proportion to the work.** Effort follows risk, and a test nobody would miss costs review, CI and every later change:

  | The work                                         | Tests it gets                                                           |
  | ------------------------------------------------ | ----------------------------------------------------------------------- |
  | A spike                                          | None. Nothing it builds ships                                           |
  | A small change off the critical paths            | The author's own tests. A defect gets a test that fails without the fix |
  | An iteration with an outcome someone can observe | Its scenarios' tests too, written by someone who will not build it      |
  | Work on a critical path                          | Both, and the maintainer reads the scenarios and the code               |

- **The second author is for a requirement that could be misread:** a builder's test shares the builder's reading of what is wanted. Where the outcome fits in a line and the builder's test states it as plainly, no second set is written, and review reads that test against the scenario.
- **A scenario says what is new.** It does not restate what the code below already does and has tests for.
- **An integration test checks our assumption, not the other side.** It is written where the other side's behaviour is undocumented, ambiguous or changing. What it showed is then pinned in the cheap test, with its reason. The real run need not be repeated, unless it is of a system we don't choose ([§3](#3-fakes-and-shared-helpers)).
- **Try more than the usual case.** Bugs come through where only the expected input and machine were tried:
  - a second project, a second document in a file, an empty value, a list where a string is expected;
  - the other operating system, where the code branches on it;
  - a tool that prints nothing, fails, is missing or answers out of format;
  - each command that shares a behaviour, such as cleaning up on an interrupt, not one of them.
- **A rule kept in two places belongs in one,** such as a check and the play that read the same file. Move it into a module both call, as the `topology-schema` check shares its validation with the inventory: in the same change when that is small, otherwise as an issue. Until it is one, a test compares the two, or one accepts what the other refuses.

## 3. Fakes and shared helpers

A fake, stub or mock is a belief about something the test did not run. It is sound when something else holds that belief: a type the compiler checks, the replaced part's own tests, output taken from a real run, or a live proof. It earns its place when running the real thing would cost the test more than the belief does.

**A fake shares our mistakes.** It answers only what we thought of. Where our picture of the real system is wrong, the code and the fake are wrong together, and the test passes. Recorded output is better, but it speaks only for the systems it was recorded on: `autark8s host pull` passed on the output of two servers, and refused every server with a zram disk, which neither had.

- **Code that reads a system we don't choose, such as an adopter's server, also runs against a real one in CI.** One good run is enough. The variations, and the failures a real system won't give on demand, stay with the fakes.
- **Put that run in a job that already starts such a system.** The `jump` job of `install-vm` boots Debian and AlmaLinux for the install, and runs `host pull` on both first.

For every fake:

- **Test the part that holds the new behaviour.** A change to how a path is computed is shown by a test of the function that computes it, not by a run of the command above it with everything the command needs.
- **Between two parts of our own, a mock is sound when the replaced part has its own tests and the compiler holds its signature.** In Go, the caller reaches it through a package variable of function type or an interface, and the test sets its own ([§5](#5-go-tests)). The caller's test then needs none of what the replaced part needs. The mock answers as that part's contract says, never with whatever makes the test pass.
- **Where nothing holds the signature, our parts run together:** a script that calls the checkout's `autark8s`, a role and its filter, a check and its library. A fake between them can drift from the real part with no test failing.
- **A tool that runs here offline runs for real where that is cheap:** the binaries `mise.toml` pins, such as `sops` on a fixture's keys, `kustomize`, `tofu validate` and `mise` itself. A fake of one is a belief that nothing checks. One is fair where the real tool is slow, or can't be made to fail the way the test needs.
- **A fake stands in for what reaches a host, a cluster, a provider or the network** (`ssh`, `kubectl`, `curl` for the Robot API), **for what would change this machine** (the disk tools), **and for what can't give the same answer twice,** such as the clock.
- **It prints what the real tool prints, where it prints it,** and fails the way the real tool fails. A fake more forgiving than the tool hides the fault the test exists for. Take its output from a real run when one exists.
- **It goes first on `PATH` and records its arguments to a file.** For code whose work is to drive other tools, the calls and their order are the outcome, and the test asserts them. Between our own parts, a test asserts outcomes, not calls.
- **Each tool has one fake, shared by every suite that needs it.** Copies drift apart, and then two suites believe different things about one tool. Before writing one, search for the one that exists.
- **A test that skips a step tests less than it says.** A step left out because it needs set-up the tests lack is listed in [testing.md](testing.md#3-what-the-tests-cant-show).
- **Adding a fake so that a failing test passes weakens the test.** So does making one more forgiving. Stop, and say so. A fake a new test is designed around is not that.

Helpers follow the same rule: one, shared, where suites would repeat each other.

| What is shared                                           | Where it lives                                                                                                      |
| -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| A bats helper: a fixture copy, a set-up, a fake          | A `.bash` file in `tests/scripts/` that suites `load`, as [linux-only.bash](../../tests/scripts/linux-only.bash) is |
| What every script test needs once, such as the built CLI | A file task they depend on, as [build/cli](../../mise-tasks/build/cli)                                              |
| A Go helper or fake for one package's users              | A `<package>test` package beside it, as `cli/internal/tool/tooltest` and `cli/internal/dns/dnstest` are             |
| Fixtures of real output                                  | `tests/scripts/fixtures/`                                                                                           |

- **A file that holds several subjects is split by subject,** with the same count of tests after as before. A change to one subject then reruns and conflicts with only its own file.
- **A name says what the case proves,** so a failure reads as a sentence about the behaviour.

## 4. Script tests

A script test is a bats file that is a mise file task ([below](#test-files-as-tasks)). `mise run test` runs all script tests and unit tests; `mise run test <file>` runs one test file under `mise-tasks/tests/*/*`, and so does `mise run tests:<flow>:<name>`. Where they run in CI is in [testing.md](testing.md#2-where-they-run).

From here on, a hard rule names what holds it. `Nothing` means only review does, and review can miss: those are the rules to move into a check.

| Rule                                                                                                                                                                                                                      | Why                                                                                          | Held by                                                   |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| A test shares nothing with another: its files go in `$BATS_TEST_TMPDIR` or a `mktemp` folder, never a fixed path                                                                                                          | Test tasks run at once, so a shared path fails one run in many                               | Nothing                                                   |
| A test never changes this machine: no `nmcli`, `ip` or `sysctl` for real. `nmcli --offline`, and `nft -c` under `unshare -rn`, change nothing                                                                             | The workstation's network is real                                                            | Nothing                                                   |
| A test reads its fixture, which may be a copy of the repo's files, never the checkout itself. One that runs under a git hook unsets `GIT_DIR` and its kin                                                                 | The hook exports them, and tools that find files through git then read the real repo         | Nothing                                                   |
| No test runs every check on the real repo                                                                                                                                                                                 | `mise run pre-push` already runs `autark8s check` on it beside the tests                     | Nothing                                                   |
| A test that needs a tool, or a capability of the machine, skips and says why: `skip "xorriso is not installed"`                                                                                                           | A workstation then runs more tests than CI does, and none fails for what the machine lacks   | `mise run lint:skip-reasons`, for a `skip` with no reason |
| A secret a test must hide is a sentinel: a known value the test plants, and asserts is in no output, log or file                                                                                                          | Only a known value can be searched for. Secrets in fixtures are throwaway, made by the test  | Nothing                                                   |
| A decrypted fixture file stays in memory: a private tmpfs folder as `XDG_RUNTIME_DIR`, such as `mktemp -d /dev/shm/autark8s-test.XXXXXX`, skipping when `/dev/shm` isn't tmpfs, or on macOS the RAM disk `autark8s` makes | A test must not teach a habit that would put a real secret on disk                           | Nothing                                                   |
| No negated command in the middle of a test                                                                                                                                                                                | bats runs a test with `set -e`, and bash never stops on `! cmd`, so the line asserts nothing | `mise run lint:shell` (shellcheck SC2314)                 |
| A time limit leaves room for a busy runner. Only a test of the limit itself sets a short one                                                                                                                              | Test tasks run at once, so a step that takes a second alone can take several                 | Nothing                                                   |

### Test files as tasks

A file task is an executable bats file, `mise-tasks/tests/<flow>/<name>`, grouped by what someone is doing: `manage-hosts`, `manage-clusters`, `manage-projects`, `release-platform`, `develop-platform`. mise replays it from its cache while nothing it reads has changed. A failure is never stored. The task's `TMPDIR` is a folder of its own that goes when the task ends or is stopped, so `mktemp` under `$TMPDIR` needs no cleanup of its own; an explicit path such as `/dev/shm/...` still does. When the caller's `TMPDIR` is too long for Unix sockets below it, the task's folder is made under `/tmp/traced-<uid>` instead. [helm-values-refs](../../mise-tasks/tests/manage-clusters/helm-values-refs) is one to copy, and the header of [scripts/traced](../../scripts/traced), the file's interpreter, says what it does.

`unit:*`, `integration:*`, `lint:go`, `lint:shell`, `lint:workflows`, `lint:schemas` and `check-fixture` are cached the same way, and the same rules hold for their `sources`. A lint that needs a list of files takes it from `TRACED_SOURCE_FILES` (`scripts/traced --source-files`), not from a list of its own or a search of the tree.

An ordinary run traces nothing: it runs the task and stores its pass. A pull request traces, with `strace`, the tasks whose file it adds or changes, and fails a short list. The nightly run traces every task: a short list that comes from other code, such as a new Go test, is found only there, and its pass can be replayed until then. Run the trace for a new test, and after a change to what a test reads (Linux): `TRACED_WRITE=1 mise run -f tests:<flow>:<name>` adds what is missing to `sources`, and `TRACED=1 mise run -f <task>` only checks. Read what it added.

Where a task reads much of a tree, it lists the tree (`<folder>/**`, with `"!@gitignore"`), not its files one by one. A new folder is on no list of names, so its change would replay an old pass. `TRACED_WRITE=1` folds six or more missing paths under one top folder into `<folder>/**`. A lint run with `--source-files` keeps naming its files.

| Rule                                                                                                                                                                                                                                                                        | Why                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Held by                                                                                                                                                 |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The header's `sources` list everything the test reads, a shared helper included: a file it opened or looked for, a folder it listed (`<folder>/**`); files a tool opens without affecting its output go on an `ambient:` line in `cache.command_inputs` (as in `build/cli`) | mise replays a passed test until a source changes, so a missing one hides a failure                                                                                                                                                                                                                                                                                                                                                                            | The trace, which names what is missing                                                                                                                  |
| A glob that takes Python files ends the list with `"!@gitignore"` or `"!**/__pycache__/**"`                                                                                                                                                                                 | The bytecode Python writes would change the key, and the pass would not be stored or replayed                                                                                                                                                                                                                                                                                                                                                                  | `scripts/traced`                                                                                                                                        |
| A test whose reads can't be traced, such as one that runs a container with Docker, whose daemon reads the files, declares no `sources` and no `cache`, and runs every time                                                                                                  | A list nothing can check can't be trusted with a pass                                                                                                                                                                                                                                                                                                                                                                                                          | Nothing                                                                                                                                                 |
| The header has `output="summary"` and `outputs=[".cache/test-notes/<flow>-<name>"]`: a passing task prints one line, and its skipped tests are written there for the list at the end of the run                                                                             | Without the output, a replayed pass would lose its skips                                                                                                                                                                                                                                                                                                                                                                                                       | `scripts/traced` for `outputs=[...]` on `bats` tasks; nothing for `output="summary"`                                                                    |
| A task runs its tests one at a time. A file too long for that is split by behaviour, its helpers in a `.bash` file of `tests/scripts/` that each part loads                                                                                                                 | `mise run -j` is the one limit on what runs at once                                                                                                                                                                                                                                                                                                                                                                                                            | Nothing                                                                                                                                                 |
| A test depends on what builds its input: `depends=["build:cli"]` for the checkout's `autark8s`, `depends=["ansible-deps"]` for the collections. What tests share is a file task too                                                                                         | A test that finds its input by luck passes on one machine only                                                                                                                                                                                                                                                                                                                                                                                                 | `scripts/traced`: without `build:cli` no `autark8s` is on `PATH`                                                                                        |
| A tool that looks for files in the working folder runs from `$BATS_TEST_TMPDIR`                                                                                                                                                                                             | Otherwise it looks for them in the repository, and they become sources                                                                                                                                                                                                                                                                                                                                                                                         | The nightly trace                                                                                                                                       |
| The file is executable                                                                                                                                                                                                                                                      | mise takes no other file for a task, so its tests would not run                                                                                                                                                                                                                                                                                                                                                                                                | [scripts/check-test-modes](../../scripts/check-test-modes)                                                                                              |
| A test that skips for something a machine may lack adds it to [scripts/test-capabilities](../../scripts/test-capabilities)                                                                                                                                                  | Its output is in every cached task's key, so a result from a machine without it is not replayed on one with it                                                                                                                                                                                                                                                                                                                                                 | `mise run lint:skip-capabilities` (scans `mise-tasks/tests/` and `tests/scripts/`), for a tool looked up and skipped for on one line. Nothing otherwise |
| The verdict never depends on the clock, the network or an environment variable                                                                                                                                                                                              | No list holds them, so the cache replays a stale pass. A test that must run every time stays out of the cache. The exception is a download that never changes and that a source names, as the [update journey](update-journey.md#2-when-a-pass-is-replayed)'s downloaded CLIs are. The other is [any cluster in containers](../../tests/scripts/talos_containers.bash), whose nodes pull the Kubernetes images by version tag: a registry outage fails the run | Nothing: only the nightly run with no stored results would show it                                                                                      |

### Roles and scripts that change a machine

These are tested on rendered scenarios and fakes, on this machine, or on [a host in a container](#a-host-in-a-container). None reaches a real host. A failure here can destroy data, so each lesson was placed after one cost.

- **A decision that can destroy data is a pure filter:** raw command output and the host file in, refusals and an ordered list of actions out, as the storage planner and the install guard are. Its rules are unit-tested ([§6](#6-python-unit-tests)), and the script tests keep only the role's wiring around it.
  - Every plan passes an invariant that works out what must not be touched from the raw outputs alone, never by asking the planner. It catches a plan no single test expected.
  - It is tested with bad observations, not only bad declarations: a command that prints nothing, fails, is missing or isn't in its format must be a refusal. An empty answer read as "nothing there" is how an intact array gets destroyed.
  - A change to the storage planner is also dry-run on every existing host, expecting an empty plan, before the work and after it. It is the only check of new planner code against real hosts.
- **A test gives devices in an order the code doesn't expect,** and with names that changed: code finds a device by its ID ([design/hosts.md](../../design/hosts.md#how-a-device-is-found)).
- **A capture from a real host becomes a fixture before the code is written.** A real install on a mirror has a third array and two signatures on the EFI array's members, which a design taken from the docs missed.
- **A test of calls and their order runs the real tools where a container holds them,** with a wrapper that notes each call and runs the tool ([network-activate](../../mise-tasks/tests/manage-hosts/network-activate)).
- **A step that could harm this machine runs on a `PATH` of the fakes and the few basics it needs,** and nothing else ([storage-ops](../../mise-tasks/tests/manage-hosts/storage-ops)). With the fakes only put first, a tool nobody faked is the machine's own.
- **A playbook runs whole in a fixture repo** whose hosts have TEST-NET addresses (RFC 5737), with a fake `ssh` that plays the server ([install-play-real-run](../../mise-tasks/tests/manage-hosts/install-play-real-run)).
- **A test of a guard checks which tasks ran,** not only the exit code. A run that stops early can exit 0 having run nothing.
- **A procedure's guards are shell, and are exercised like shell:** against a fake device tree, in an interactive shell without `set -e`, for each mistyped or empty name. A guard that looks only at the arrays the good drive belongs to passes with the two ids swapped.

### A host in a container

[reboot-container](../../mise-tasks/tests/manage-hosts/reboot-container) runs a playbook on an AlmaLinux container with systemd and SSH, which [test_host.bash](../../tests/scripts/test_host.bash) starts. [network-activate](../../mise-tasks/tests/manage-hosts/network-activate) and [network-unlock](../../mise-tasks/tests/manage-hosts/network-unlock) run the real NetworkManager, `grubby` and `nm-initrd-generator` there. [storage-luks-container](../../mise-tasks/tests/manage-hosts/storage-luks-container) runs the real `cryptsetup` on an image file, and [storage-keyfile-container](../../mise-tasks/tests/manage-hosts/storage-keyfile-container) writes keyfiles to a full tmpfs.

- **It is for a step that would change the machine the tests run on,** such as a reboot, and whose fake would have to answer as the test expects. A fake `ssh-keyscan` hid that the reboot playbook took a running host for a rebooted one.
- **It costs more than a fake:** seconds per test, and in CI the image is built for every run that isn't replayed. A step that fakes can hold stays with them.
- **It has no kernel, drive, network card or initramfs of its own.** What needs one is for [the VM tests](#the-vm-tests).
- **It has a network namespace of its own.** With `NET_ADMIN`, which reaches nothing outside it, a veth stands for a card.
- **A fake stays for what the test must make happen at one exact moment,** as a wrapper that does it and then runs the real tool.
- **The test proves that it is in the container before it changes anything,** with `assert_in_test_host`. The container gets no socket, device or namespace of this machine.
- **Its pass can be stored.** podman has no daemon, so `strace` follows it, and `sources` names the image's `Containerfile*` (the `Containerfile` and its ignore file). The packages in the image are the newest when it was built, which no source shows. Before the first traced run (`TRACED=1`) after a boot, run `podman unshare true`: `newuidmap` fails under `strace`, and isn't called again once podman has its user namespace.
- **It runs with rootless podman on Linux,** skips elsewhere, and fails in CI where podman is missing.

### The VM tests

`mise run host-vm` runs the `host` playbook and `mise run install-vm` the `install` playbook, for real against QEMU VMs they start and throw away. `mise run jump-vm` runs the `install` playbook only until the installer answers, in about a minute for each starting system. Before that it checks what `host add --read-hardware` and `host pull` read from both. `mise run wipe-vm` installs a host, wipes it with the `wipe` playbook and reads its disks from outside. The headers of [tests/host-vm/run](../../tests/host-vm/run), [tests/host-vm/install](../../tests/host-vm/install), [tests/host-vm/jump](../../tests/host-vm/jump) and [tests/host-vm/wipe](../../tests/host-vm/wipe) say what a run does, its options, what it needs and where a failed run keeps its logs.

- **What a playbook must leave is one line per expectation:** [tests/host-vm/verify](../../tests/host-vm/verify) for the `host` playbook, [tests/host-vm/check-install](../../tests/host-vm/check-install) for the install. A role that sets up something new, or a change to what the kickstart makes, adds its line there.
- **A change that must not alter a host,** such as a refactor of a role, is run with `tests/host-vm/run upgrade --base <commit> --no-change`.
- **A change to a storage role resize, removal, or devices-file step** is checked in CI by `tests/host-vm/run in-use`, on a host whose volume groups hold data. Each `in_use_change` call passes the step kinds to `took_steps`, so a new kind of step is added to the call that reaches it, and runs the playbook a second time, failing if anything changes or if it does not read the drives exactly once. Only a stub runs `resume_pvmove` ([testing.md](testing.md#3-what-the-tests-cant-show)).
- **A storage role creation step** runs in `tests/host-vm/run fresh` (and in `in-use` setup) without a `took_steps` check.
- **A change to how the storage role finds, removes or creates a device** is run with `tests/host-vm/run clone --only data` and `--only plain`, by hand: no CI job does. Each copies a group's drive onto a spare one, then checks that a no-change run passes and names both, and that resizing the group bigger, removing it, or deleting an undeclared partition refuses and leaves the copy as it was.

### Both sets of tools

Scripts and tests run with bash 5 or later. What an adopter runs, such as the checks the CLI ships, works on GNU tools and on BSD tools. For the rest, these rules are advice: a contributor's script on a Mac is best effort.

| Rule                                                                                              | Why                                                                                          | Held by                                                                                               |
| ------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| bash 5 or later. Its features are fine: `declare -A`, `mapfile`, `${x,,}`                         | macOS ships bash 3.2                                                                         | [scripts/lib/lib.sh](../../scripts/lib/lib.sh), which refuses an older one and says how to install it |
| One form of each command that works with both sets of tools, not a branch on the operating system | A branch is run on one system only                                                           | Nothing                                                                                               |
| A project's embedded checks use no `rg` or `fd`                                                   | The root `mise.toml` pins them for contributors. Adopters don't have them                    | `mise run lint:embedded-check-tools`                                                                  |
| `cmd \| grep -q` under `pipefail`: read the output into a variable first                          | `grep` exits early, `cmd` gets SIGPIPE, and the pipe fails                                   | `mise run lint:shell` (shellcheck SC2337)                                                             |
| A variable an EXIT trap reads is global                                                           | The trap can't see a `local` once the function has returned                                  | Nothing                                                                                               |
| Load the repository's `mise env` before moving to a fixture or changing `HOME`                    | mise shims pick a tool version by the current folder. A task has the tools on `PATH` already | Nothing                                                                                               |

The forms that work with both:

- no `sed -i`: write to a temp file and copy it back;
- `paste -sd, -`, with the `-`, and `base64 --decode`, not `-d`;
- prefer a single-form `ls -l` check for file modes (for example, `[[ $(ls -l "$key") == -rw-------* ]]`); `stat -c %a` exists only in GNU, so use `stat -c %a "$file" 2>/dev/null || stat -f %Lp "$file"` only when the octal mode is required;
- `wc -l` and `wc -c` pad their counts with spaces on macOS: use them in `$((...))` or with numeric `-eq`, never in a string.

### Kind tests

A component's test is the file task `mise-tasks/kind/<its folder's name>` ([testing.md](testing.md#the-kind-tests)). It sources [tests/kind/lib.sh](../../tests/kind/lib.sh), installs the component and what it depends on with `apply` and `released`, and does its job with `eventually`, which waits for a condition with a limit and names the step that failed.

- **Its sources** are every folder it reads, whole. A folder left out replays a pass the change broke.
- **The job is what an adopter gets from the component,** not that its pods are ready.
- **An outside service is a `container` beside the cluster,** under the name the sample project gives it. Secrets are made for the run.
- **A test that needs much of a 16 GB runner's memory,** or times out beside another, runs by itself: `#MISE tags=["alone"]` in its file.
- **Take its line out** of [tests/kind/left-out](../../tests/kind/left-out).

## 5. Go tests

The CLI, the dev platform and ADI are tested with `go test`, a task for each area: `mise run unit:<area>`, with line coverage. The CLI's tests also run under Go's race detector each night (`mise run unit:cli-race`, with no coverage or minimum), so a test of code that goroutines share calls it from more than one.

### Unit or integration, in the CLI

|           | Unit test                             | Integration test                                                                                                              |
| --------- | ------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| Checks    | What one package computes             | A command, or a flow across packages                                                                                          |
| May use   | Files it writes in a temporary folder | A whole project, stub programs, the real tools                                                                                |
| Lives     | Beside the code                       | In its area's suite: `cli/tests/ingest/`, `cli/tests/hostremove/` or `cli/tests/update/`                                      |
| Runs with | `mise run unit:cli`                   | `mise run integration:signals-ingest`, `integration:host-remove` or `integration:update`, all with `mise run 'integration:*'` |

- **A test that runs a command, starts a stub program or drives a project through several packages is an integration test.** A unit test may run `git` on local files, such as a repository it makes; it runs no built CLI, no stub program and no other tool. The other areas' integration tests are still beside the code they test, and run with the unit tests.
- **A new suite** is a folder in `cli/tests/`, a task in `mise-tasks/integration/`, a name in the matrix of the `integration` job of [check.yaml](../../.github/workflows/check.yaml), and a folder that `unit:cli` leaves out.
- **Coverage is reported apart** ([testing.md](testing.md#2-where-they-run)). Only the unit tests have a minimum.

### Writing one

- **A unit test may test a package's internals directly,** helpers included, to verify their behaviour. A test of what a command or step does goes through the package's interface, so it survives a refactor.
- **A call that a test replaces goes through a package variable of function type, or an interface,** as `goos` and `volumes` do in [runtimedir.go](../../cli/internal/runtimedir/runtimedir.go). The test sets it and puts it back in a cleanup. Its replacement must have the same signature, so a change to the contract breaks the test's build.
- **A helper or a fake that a second package needs moves to a `<package>test` package** ([§3](#3-fakes-and-shared-helpers)). It is not written again.
- **A test writes a program it will run with `tooltest.WriteProgram`,** never `os.WriteFile`. A process forked by a test running beside it can hold the file open for writing, and running it then fails with `text file busy` ([golang/go#22315](https://github.com/golang/go/issues/22315)). `tooltest.Stub` writes through it.
- **A branch on the operating system is tested for each one,** by passing the system in. A pull request runs the tests on Linux only; the `macos` job runs only the tests of the CLI's packages with code for macOS, daily on `main` and by hand. A package that gets such code is added to [its list](../../.github/workflows/macos.yaml).
- **A test that changes the environment, the working folder or a package variable can't run in parallel.** Passing the value in as an argument keeps it parallel. Neither is the rule: take the argument where the function already has a place for it, and the variable where an argument would split a function only for its test.

## 6. Python unit tests

The host collection's filter plugins decide what the roles do, so each has unit tests in `ansible/ansible_collections/autark8s/host/tests/unit/plugins/filter/`. The action plugins have interface tests in `tests/unit/plugins/action/`. Both are run by `mise run unit:host-plugins`. A program that a role puts on a host is tested the same way, in `tests/unit/roles/`. The coverage figure is of `plugins/` and `roles/`, with the files that no unit test loads.

- **A test gives the function the values it needs,** built in the test from small helpers, not a rendered fixture. Values given directly reach the paths a fixture never does: each refusal, each branch of a plan.
- **The script tests keep only what the units can't show:** the role's tasks around a filter, the order of calls to faked tools, the playbook's wiring.

## 7. OpenTofu module tests

The module tests run in `tofu test`, through the `tofu-test` check.

| Rule                                                                                                                                                               | Why                                                                                                              | Held by                                          |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ |
| The providers are mocked                                                                                                                                           | A provider reaches an account. The test pins the shape of what a module builds, not what a provider does with it | The module tests                                 |
| A fact found by a real apply goes back into the module test: an assertion with a comment saying why, and a mock default for any computed attribute the module uses | Only a real apply shows what a provider does, and the next change must not lose it                               | Nothing                                          |
| After every real apply, `plan -detailed-exitcode` exits 0, and again after a VM restart                                                                            | A plan that is not empty changes the machine on every run                                                        | Nothing: a [live proof](live-proofs.md) shows it |
| A precondition's `error_message` guards every value it reads, as the condition does                                                                                | It is evaluated even when the condition holds, so a null value fails every plan                                  | The module tests                                 |

A test-only root is allowed when a check needs a module's output without a provider: `tofu/tests/network` and `tofu/tests/render`.

## 8. Writing a check

| Rule                                                                                                                                                                                                                                                                           | Enforced by                                                                                                              |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------ |
| The native topology-schema check shares validation with inventory. A check of a project's files is one file, `<name>.sh`, that defines `check_<name>`, in `cli/internal/check/home/check.d/`                                                                                   | The runner, `autark8s check` ([cli/internal/check/check.go](../../cli/internal/check/check.go)), which embeds the folder |
| A check of this repo's own files is a file task, `mise-tasks/check/<name>`, that defines `check_<name>` and ends with `run_check <name> "$@"`                                                                                                                                  | [scripts/lib/check-task.sh](../../scripts/lib/check-task.sh); its tests run it on a fixture                              |
| Every task file that `mise run check` should run has `#MISE tags=["check"]`                                                                                                                                                                                                    | [scripts/check-task-tags](../../scripts/check-task-tags), for a file that nothing runs                                   |
| A check lists its `sources` and `cache`, as a [test file](#test-files-as-tasks) does; a whole folder when in doubt. One that takes milliseconds, or reads every file, lists none and runs every time                                                                           | `TRACED=1 mise run -f check:<name>`, and the nightly run                                                                 |
| A check writes only to its own `mktemp` folder, to a download cache under `.cache/`, and, in a task, what a tool must write beside what it reads, which git ignores (`tofu init`'s `.terraform/`), and its pass under `.cache/check/`; it depends on no other check having run | Review; the checks run in parallel                                                                                       |
| A check's `mktemp` folders go when the run ends, also when it is stopped by INT, TERM or HUP                                                                                                                                                                                   | The runner, which points `TMPDIR` into its own folder and removes it                                                     |
| A check prints each offending path and returns non-zero to fail                                                                                                                                                                                                                | Review                                                                                                                   |
| A check has a passing fixture and a failing one that asserts the message                                                                                                                                                                                                       | Review, in [mise-tasks/tests/manage-projects/check](../../mise-tasks/tests/manage-projects/check)                        |

- **A check installs nothing.** One that reads what `mise run setup` installs fails when it is missing, with a message that names the command.
- **A check lists files with `check_files`,** which returns what git would commit: tracked files, plus untracked ones that aren't ignored. It prints each path once, one per line and unquoted, and leaves out deleted files and names with a line break.
- **A new check is trusted only after it has failed on a case that must fail.** A query that prints nothing makes a check pass on everything.
