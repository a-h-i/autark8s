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
- **Coverage finds untested paths. It is not a target.** A line is covered by a test of what it does, not by a call made to reach it. `mise run test-go` and `mise run test-python` print the reports.

## 2. Which test to write

| Kind        | Proves                                             | Runs against                                                                                              |
| ----------- | -------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| Unit        | A part behaves as its interface says               | The part, with our own code used for real, and fakes only at the edge ([§3](#3-fakes-and-shared-helpers)) |
| Integration | An assumption of ours about something else holds   | The real thing: a VM, a kind cluster, a provider's sandbox zone                                           |
| End-to-end  | An outcome works for an adopter, through the whole | A project's commands against the dev platform                                                             |

[testing.md](testing.md#1-the-approach) says which layer each part of the platform is tested at.

- **A change adds its test where the code's tests are:**

  | A change to                            | Adds or extends                                                                    |
  | -------------------------------------- | ---------------------------------------------------------------------------------- |
  | Go code                                | The package's `*_test.go` ([§5](#5-go-tests))                                      |
  | A script                               | Its script test ([§4](#4-script-tests)), proven on BSD tools by the `macos` job    |
  | A filter plugin of the host collection | `tests/unit/plugins/filter/test_<plugin>.py` ([§6](#6-python-unit-tests))          |
  | A module                               | An assertion in the module's `tests/*.tftest.hcl` ([§7](#7-opentofu-module-tests)) |
  | A check                                | Its file and its two fixtures ([§8](#8-writing-a-check))                           |

- **A defect gets a test that fails without the fix.** Otherwise nothing shows it is fixed, or keeps it fixed.
- **An integration test checks our assumption, not the other side.** It is written where the other side's behaviour is undocumented, ambiguous or changing. What it showed is then pinned in the cheap test, with its reason, so the real run need not be repeated.
- **An iteration's scenarios are written by someone who will not build it,** and their tests are not the builder's to change. A test an author writes for their own work shares their misunderstanding of what was wanted.
- **Try more than the usual case.** Bugs come through where only the expected input and machine were tried:
  - a second project, a second document in a file, an empty value, a list where a string is expected;
  - the other operating system, where the code branches on it;
  - a tool that prints nothing, fails, is missing or answers out of format;
  - each command that shares a behaviour, such as cleaning up on an interrupt, not one of them.
- **A rule kept in two places belongs in one,** such as a check and the play that read the same file. Move it into a module both call, as the `topology-schema` check shares its validation with the inventory: in the same change when that is small, otherwise as an issue. Until it is one, a test compares the two, or one accepts what the other refuses.

## 3. Fakes and shared helpers

A fake, stub or mock serves the code under test, never the test. Each one is a belief about something we did not run, so there are as few as the test can do with.

- **Our own code runs for real:** the checkout's `autark8s`, our scripts, roles and modules. A fake between two of our own parts hides whether they fit.
- **A tool that runs here offline runs for real too:** the binaries `mise.toml` pins, such as `sops` on a fixture's keys, `kustomize`, `tofu validate` and `mise` itself. A fake of one can only be more forgiving than the tool.
- **A fake stands in for what reaches a host, a cluster, a provider or the network** (`ssh`, `kubectl`, `curl` for the Robot API), **for what would change this machine** (`nmcli`, the disk tools), **and for what can't give the same answer twice,** such as the clock.
- **It prints what the real tool prints, where it prints it,** and fails the way the real tool fails. A fake more forgiving than the tool hides the fault the test exists for. Take its output from a real run when one exists.
- **It goes first on `PATH` and records its arguments to a file.** For code whose work is to drive other tools, the calls and their order are the outcome, and the test asserts them. Between our own parts, a test asserts outcomes, not calls.
- **Each tool has one fake, shared by every suite that needs it.** Copies drift apart, and then two suites believe different things about one tool. Before writing one, search for the one that exists.
- **A test that skips a step tests less than it says.** A step left out because it needs set-up the tests lack is listed in [testing.md](testing.md#3-what-the-tests-cant-show).
- **Adding a fake so that a test passes weakens the test.** So does making one more forgiving. Stop, and say so.

Helpers follow the same rule: one, shared, where suites would repeat each other.

| What is shared                                           | Where it lives                                                                                                      |
| -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| A bats helper: a fixture copy, a set-up, a fake          | A `.bash` file in `tests/scripts/` that suites `load`, as [linux-only.bash](../../tests/scripts/linux-only.bash) is |
| What every script test needs once, such as the built CLI | [setup_suite.bash](../../tests/scripts/setup_suite.bash)                                                            |
| A Go helper or fake for one package's users              | A `<package>test` package beside it, as `cli/internal/tool/tooltest` and `cli/internal/dns/dnstest` are             |
| Fixtures of real output                                  | `tests/scripts/fixtures/`                                                                                           |

- **A file that holds several subjects is split by subject,** with the same count of tests after as before. A change to one subject then reruns and conflicts with only its own file.
- **A name says what the case proves,** so a failure reads as a sentence about the behaviour.

## 4. Script tests

- **A test file is a mise file task, or a file of `tests/scripts/`.** `mise run test` runs both, `mise run test <file>` one, and `mise run test:<area>:<name>` a task. A new test file is a task ([below](#test-files-as-tasks)).
- **Tests run in parallel** (`bats --jobs`, through rush). A test shares nothing with another: its files go in its own `$BATS_TEST_TMPDIR` or a `mktemp` folder, never a fixed path.
- **Tests never touch real state.**
  - A test builds a fixture tree in `$BATS_TEST_TMPDIR`. A check runs against it with `autark8s check --root <dir> --only <name>`.
  - A test that needs the runtime folder uses a fresh tmpfs folder, `mktemp -d /dev/shm/autark8s-test.XXXXXX`, and skips when `/dev/shm` isn't tmpfs.
  - A git hook exports `GIT_DIR` and its kin for the real repo. The tests of `autark8s check` and `scripts/pre-push` unset them, so tools that find files through git read the fixture.
  - Never run a network tool such as `nmcli`, `ip` or `sysctl` for real in a test: the workstation's network is real. `nmcli --offline`, and `nft -c` in a private namespace (`unshare -rn`), change nothing.
- **A test that needs a tool, or a capability of the machine, skips and says why:** `skip "xorriso is not installed"`, `skip "/dev/shm is not tmpfs"`. It never fails for a missing one, so a workstation runs more tests than CI does.
- **A secret a test must hide is a sentinel.** The test plants a known value and asserts it appears in no output, log or file. Secrets in fixtures are throwaway, made by the test.
- **Never put a `! cmd` line in the middle of a test.** bats runs a test with `set -e`, and bash never stops on a negated command, so the line asserts nothing unless it is the test's last. Write `if cmd; then echo "why it failed"; return 1; fi`.
- **A time limit in a test leaves room for a busy runner.** Every test file runs at once, so a step that takes a second alone can take several. Only a test of the limit itself sets a short one.
- **No test runs every check on the real repo.** `mise run pre-push` runs `autark8s check` on it beside the tests, so a new check can't land while the repo fails it.

### Test files as tasks

A file task is an executable bats file, `mise-tasks/test/<area>/<name>`, that mise replays from its cache while nothing it reads has changed. A failure is never stored. [helm-values-refs](../../mise-tasks/test/k8s/helm-values-refs) is one to copy.

- **The header lists what the test reads,** in `sources`: plain paths, `*`, `**` and `?`. [scripts/traced](../../scripts/traced), the file's interpreter, runs the test under `strace` and fails it when the list is short, naming what is missing: a file it opened, a file it looked for and did not find, a folder it listed (`<folder>/**`). `TRACED_WRITE=1 mise run test:<area>:<name>` adds them. Read what it added: a glob is often better than many names.
- **A test depends on what builds its input:** `depends=["build:cli"]` puts the checkout's `autark8s` on `PATH`, and no task without it finds one. `depends=["ansible-deps"]` installs the collections. What tests share is a file task too, since a task of `mise.toml` has the whole of `mise.toml` in its key.
- **A test that skips for something a machine may lack** adds it to [scripts/test-capabilities](../../scripts/test-capabilities), whose output is in every task's key.
- **The test never reads the clock, the network or an environment variable for its verdict.** No trace sees them; only the nightly run would catch it. A test that must run every time stays out of the cache.
- **Run a tool from `$BATS_TEST_TMPDIR`** when it looks for files in the working folder, so that they are not looked for in the repository.
- **A shared file a test reads is in its `sources`** like any other.

### Roles and scripts that change a machine

These are tested on rendered scenarios and stubs, on this machine. None reaches a host, and none changes the workstation's network.

- **A decision that can destroy data is a pure filter:** raw command output and the host file in, refusals and an ordered list of actions out, as the storage planner and the install guard are. Its rules are unit-tested ([§6](#6-python-unit-tests)), and the bats tests keep only the role's wiring around it.
  - Every plan passes an invariant that works out what must not be touched from the raw outputs alone, never by asking the planner.
  - It is tested with bad observations, not only bad declarations: a command that prints nothing, fails, is missing or isn't in its format must be a refusal. An empty answer read as "nothing there" is how an intact array gets destroyed.
  - A change to the storage planner is also dry-run on every existing host, expecting an empty plan, before the work and after it. It is the only check of new planner code against real hosts.
- **A capture from a real host becomes a fixture before the code is written.** A real install on a mirror has a third array and two signatures on the EFI array's members, which a design taken from the docs missed.
- **Tasks that change a machine run against stubs that answer from a scenario,** a "before" until the first change and an "after" from then on, and record every call. The test asserts the calls and their order ([network-activate.bats](../../tests/scripts/network-activate.bats)).
- **A playbook runs whole in a fixture repo** whose hosts have TEST-NET addresses (RFC 5737), with a stub `ssh` that plays the server ([install-play.bats](../../tests/scripts/install-play.bats)). A secret it handles is a sentinel that must appear in no output or file.
- **A test of a guard checks which tasks ran,** not only the exit code. A run that stops early can exit 0 having run nothing.
- **A procedure's guards are shell, and are exercised like shell:** against a fake device tree with the disk tools stubbed, in an interactive shell without `set -e`, for each mistyped or empty name. A guard that looks only at the arrays the good drive belongs to passes with the two ids swapped.

### The VM tests

[tests/host-vm/run](../../tests/host-vm/run) (`mise run host-vm`) runs the `host` playbook, and [tests/host-vm/install](../../tests/host-vm/install) (`mise run install-vm`) the `install` playbook, for real against QEMU VMs they start and throw away. Each header says what a run does, its options, what it needs and where a failed run keeps its logs.

- **What a playbook must leave** is one line per expectation: [tests/host-vm/verify](../../tests/host-vm/verify) for the `host` playbook, [tests/host-vm/check-install](../../tests/host-vm/check-install) for the install. A role that sets up something new, or a change to what the kickstart makes, adds its line there, and the fixture gets what the role needs.
- **The host's packages are the tree's own,** built and served to the VM by the run, so a change to the package list is tested before anything is published.
- **For a change that must not alter a host,** such as a refactoring of a role, run `tests/host-vm/run upgrade --base <commit> --no-change`.

### BSD tools and bash 5

- **Scripts and tests run with bash 5 or later, on GNU tools and on BSD tools.** [scripts/lib/lib.sh](../../scripts/lib/lib.sh) refuses an older bash and says how to install one. Write one form of each command that works with both sets of tools, not a branch on the operating system:
  - bash features are fine: `declare -A`, `mapfile`, `${x,,}`;
  - no `sed -i`: write to a temp file and copy it back. `paste -sd, -`, with the `-`. `base64 --decode`, not `-d`;
  - `stat -c %a` exists only in GNU: a test tries it first and falls back to `stat -f %Lp`;
  - `wc -l` pads its count with spaces on macOS: use it in `$((...))`, never in a string;
  - `/var` is a symlink to `/private/var` on macOS, so a test that compares paths builds its fixture from `$(cd "$BATS_TEST_TMPDIR" && pwd -P)`.
- **`rg` and `fd` aren't in the shipped tools.** The root `mise.toml` pins them for contributors, but adopters don't have them, so embedded project checks can't use them. By default both skip hidden files and what `.gitignore`, `.ignore` and the user's global gitignore exclude:
  - `rg --hidden` and `fd --hidden` (`-H`) include hidden files;
  - `rg --no-ignore --hidden` (`-uu`) and `fd --no-ignore --hidden` (`-u`) include ignored files too, such as `ansible/collections/` and `.cache/`;
  - the files git would commit still come from `git ls-files`, since both tools also read ignore files git doesn't.
- **Code that runs on a host stays Linux:** the probes `autark8s hetzner host` sends over SSH, the Ansible roles, the rescue system's commands. A test that runs such code on this machine skips unless it has Linux: `load linux-only`, then `linux_only "<why>"` ([tests/scripts/linux-only.bash](../../tests/scripts/linux-only.bash)).
- **Keep decrypted fixture files in memory.** Use a private folder on tmpfs for `XDG_RUNTIME_DIR` on Linux. On macOS let `autark8s` create its RAM disk. [The runtime tests](../../cli/internal/runtimedir/runtimedir_test.go) stub macOS tools. The `macos` job runs `cluster talosconfig` twice on the small fixture to check reuse and cleanup on a real RAM disk.
- **The `macos` job is the only proof on BSD tools:** no local command stands in for a Mac. It runs on pull requests that change the CLI, the small fixture, scripts, tests or tool pins. See the [macOS workflow](../../.github/workflows/macos.yaml) for the exact paths. To run one file of tests on a pushed branch: `gh workflow run macos.yaml --ref <branch> -f tests=<file>.bats` (or `-f tests=mise-tasks/test/<area>/<name>`). It has no podman or Docker, so the tests that need one are skipped there, and so is the container part of `talos-validate`.

### Bash pitfalls

- `cmd | grep -q` under `pipefail` fails when `grep` exits early and `cmd` gets SIGPIPE. Read the output into a variable first.
- An EXIT trap can't see a `local` variable once the function has returned. Make the variable global.
- mise shims pick a tool version by the current folder. Load the repository’s `mise env` before moving to a fixture or changing `HOME`.

## 5. Go tests

The CLI, the dev platform and ADI are tested with `go test`, run with their coverage report by `mise run test-go`.

- **A test goes through the package's interface,** never its internals, so it survives a refactor.
- **A helper or a fake that a second package needs moves to a `<package>test` package** ([§3](#3-fakes-and-shared-helpers)). It is not written again.
- **A branch on the operating system is tested for each one,** by passing the system in. In CI the Go tests run on Linux only, so a macOS branch that no test passes in is run nowhere there.
- **A test that changes the environment or the working folder can't run in parallel.** Pass the value in where the code allows it.

## 6. Python unit tests

The host collection's filter plugins decide what the roles do, so each has unit tests in `ansible/ansible_collections/autark8s/host/tests/unit/plugins/filter/`, run by `mise run test-python`.

- **A test gives the function the values it needs,** built in the test from small helpers, not a rendered fixture. Values given directly reach the paths a fixture never does: each refusal, each branch of a plan.
- **One behaviour per test, named for it.** Cases of one behaviour are a `pytest.mark.parametrize` table with `ids`.
- **The script tests keep only what the units can't show:** the role's tasks around a filter, the order of calls to stubbed tools, the playbook's wiring.

## 7. OpenTofu module tests

- **The providers are mocked,** so a module test pins the shape of what a module builds, not what a provider does with it. Only a real apply shows the second.
- **A fact found by a real apply goes back into the module test:** an assertion with a comment saying why, and a mock default for any computed attribute the module uses.
- **An empty plan after an apply is a requirement.** After every real apply, `plan -detailed-exitcode` must exit 0, and again after a VM restart.
- **A precondition's `error_message` is evaluated even when its condition holds.** Guard every value it reads, as the condition does, or a null value fails every plan.
- **A test-only root is allowed** when a check needs a module's output without a provider: `tofu/tests/network` and `tofu/tests/render`.

## 8. Writing a check

| Rule                                                                                                                                                                                                                                                                 | Enforced by                                                                                                                                                         |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The native topology-schema check shares validation with inventory. A shell check is one file, `<name>.sh`, that defines `check_<name>`: in `cli/internal/check/home/check.d/` when it checks a project's files, in `scripts/check.d/` when it checks this repo's own | The runner, `autark8s check` ([cli/internal/check/check.go](../../cli/internal/check/check.go)), which embeds the first folder and takes the second with `--checks` |
| A check writes only to its own `mktemp` folder, or to a download cache under `.cache/`, and depends on no other check having run                                                                                                                                     | Review; the checks run in parallel                                                                                                                                  |
| A check's `mktemp` folders go when the run ends, also when it is stopped by INT, TERM or HUP                                                                                                                                                                         | The runner, which points `TMPDIR` into its own folder and removes it                                                                                                |
| A check prints each offending path and returns non-zero to fail                                                                                                                                                                                                      | Review                                                                                                                                                              |
| A check has a passing fixture and a failing one that asserts the message                                                                                                                                                                                             | Review, in [tests/scripts/check.bats](../../tests/scripts/check.bats)                                                                                               |

- **A check installs nothing.** One that reads what `mise run setup` installs fails when it is missing, with a message that names the command.
- **A check lists files with `check_files`,** which returns what git would commit: tracked files, plus untracked ones that aren't ignored.
- **A new check is trusted only after it has failed on a case that must fail.** A query that prints nothing makes a check pass on everything.
