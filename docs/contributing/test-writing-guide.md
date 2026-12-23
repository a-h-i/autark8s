# Test writing guide

How to write a test or a check in this repo. [testing.md](testing.md) says how the platform is tested, where the tests run, and what they can't prove.

## 1. Rules for every test

- **Write the test first, and watch it fail.** A test that never failed may not test anything.
- **Assert the reason.** A test that expects failure also requires the message, or the rule that should fire. Otherwise it passes when the tool can't run at all. The `gitleaks` test requires the rule name `private-key` in the output.
- **Break the code, or a copy of it,** and see the test fail, then restore it. Each failing fixture must trip its own precondition, not just any one.
- **Test what no other test covers.** A test exists to cover a behaviour, not to raise a count of tests or assertions. Testing a path again gives the illusion of safety and slows every run and every change for no benefit. So does asserting a path, an output line or a file's content that nothing depends on. Test each behaviour once, at the lowest layer that shows it. Code that composes other code is tested for the composition: `project.Init` for writing every file in `starterFiles` and walking `starter/dashboards`, and `starterFile.write` for how it writes each one.
- **Test behaviour.** No test asserts who imports what, and none greps or parses the source to check how it is written. A test runs the code and judges what it does.
- **No test has a metric as its subject,** neither a definition nor a value. The code around a recording call keeps its normal tests, and the `alert-rules` check holds the alert rules.
- **No test only proves that a cascade or a key works** in a store we don't implement. A test of our behaviour around one is fine.
- **A check that proves a property tests each thing on its own,** not two things expected to be equal. `sgdisk --replicate` copies the boot code, so a drive that never had `grub2-install` run on it looks like its twin: `autark8s host prove mirror` reads each drive's own core image.
- **Review each fix round's diff for new behaviour.** A fix can break the rule it restores: accepting a disagreement between two mdadm listings, meant for a mirrored system, changed what a host with one system drive plans.
- **A test covers the platform's own machinery,** in the general case. None asserts what one cluster or app was configured to do, such as a cluster's default StorageClass. A test may copy real topology files into its fixture to test generic behaviour.

## 2. Script tests

- **A test file is a mise file task, or a file of `tests/scripts/`.** `mise run test` runs both, `mise run test <file>` one, and `mise run tests:<flow>:<name>` a task. A new test file is a task ([below](#test-files-as-tasks)).
- **A task runs its tests one at a time,** and mise decides how many tasks run at once. A file too long for that is split by behaviour, its helpers in a `.bash` file of `tests/scripts/` that each part loads. No file runs its tests in parallel: `mise run -j` is the one limit. A test shares nothing with another: its files go in its own `$BATS_TEST_TMPDIR` or a `mktemp` folder, never a fixed path.
- **Tests never touch real state.**
  - A test builds a fixture tree in `$BATS_TEST_TMPDIR`. A check runs against it with `autark8s check --root <dir> --only <name>`.
  - Stubs for the tools the code calls (`ssh`, `nmcli`, `kubectl`, `helm`, `sops`, `curl` for the Robot API) go first on `PATH` and record their arguments to a file. The test then asserts what was asked for.
  - A test that needs the runtime folder uses a fresh tmpfs folder, `mktemp -d /dev/shm/autark8s-test.XXXXXX`, and skips when `/dev/shm` isn't tmpfs.
  - A git hook exports `GIT_DIR` and its kin for the real repo. The tests of `autark8s check` and `scripts/pre-push` unset them, so tools that find files through git read the fixture.
  - Never run a network tool such as `nmcli`, `ip` or `sysctl` for real in a test: the workstation's network is real. `nmcli --offline`, and `nft -c` in a private namespace (`unshare -rn`), change nothing.
- **A stub prints what the real tool prints, where it prints it,** and fails the way the real tool fails. A stub more forgiving than the tool hides the fault the test exists for. Take a fixture from a real run when one exists.
- **A test that needs a tool, or a capability of the machine, skips and says why:** `skip "xorriso is not installed"`, `skip "/dev/shm is not tmpfs"`. It never fails for a missing one, so a workstation runs more tests than CI does.
- **A secret a test must hide is a sentinel.** The test plants a known value and asserts it appears in no output, log or file. Secrets in fixtures are throwaway, made by the test.
- **Never put a `! cmd` line in the middle of a test.** bats runs a test with `set -e`, and bash never stops on a negated command, so the line asserts nothing unless it is the test's last. Write `if cmd; then echo "why it failed"; return 1; fi`.
- **A time limit in a test leaves room for a busy runner.** Test tasks run at once, so a step that takes a second alone can take several. Only a test of the limit itself sets a short one.
- **No test runs every check on the real repo.** `mise run pre-push` runs `autark8s check` on it beside the tests, so a new check can't land while the repo fails it.

### Test files as tasks

A file task is an executable bats file, `mise-tasks/tests/<flow>/<name>`, grouped by what someone is doing: `manage-hosts`, `manage-clusters`, `manage-projects`, `release-platform`, `develop-platform`. mise replays it from its cache while nothing it reads has changed. A failure is never stored. [helm-values-refs](../../mise-tasks/tests/manage-clusters/helm-values-refs) is one to copy.

- **The header lists what the test reads,** in `sources`: plain paths, `*`, `**` and `?`. A glob that takes Python files ends the list with `"!**/__pycache__/**"`, so that the bytecode Python writes is in no key.
- **Write and check the list with a trace** (Linux, with `strace`): `TRACED_WRITE=1 mise run -f tests:<flow>:<name>` adds what is missing: a file the test opened, a file it looked for and did not find, a folder it listed (`<folder>/**`). Read what it added: a glob is often better than many names. Run it for a new test and after a change to what a test reads. An ordinary run traces nothing: [scripts/traced](../../scripts/traced), the file's interpreter, traces at night and fails a short list then. `TRACED=1 mise run -f <task>` checks without writing.
- **A test whose reads cannot be traced,** such as one that runs in a container, declares no `sources` and no `cache`, and runs every time.
- **A passing task prints one line:** the header has `output="summary"` and declares `outputs=[".cache/test-notes/<flow>-<name>"]`, where `scripts/traced` writes the skipped tests for the list at the end of the run. It fails a bats task without that output.
- **A test depends on what builds its input:** `depends=["build:cli"]` puts the checkout's `autark8s` on `PATH`, and no task without it finds one. `depends=["ansible-deps"]` installs the collections. What tests share is a file task too, since a task of `mise.toml` has the whole of `mise.toml` in its key.
- **The paths every task looks for,** such as a `setup_suite.bash`, are listed once, in [scripts/test-capabilities](../../scripts/test-capabilities), not in `sources`.
- **A test that skips for something a machine may lack** adds it to [scripts/test-capabilities](../../scripts/test-capabilities), whose output is in every task's key.
- **The test never reads the clock, the network or an environment variable for its verdict.** No list holds them; only the nightly run would catch it. A test that must run every time stays out of the cache.
- **Run a tool from `$BATS_TEST_TMPDIR`** when it looks for files in the working folder, so that they are not looked for in the repository.

### Roles and scripts that change a machine

These are tested on rendered scenarios and stubs, on this machine. None reaches a host, and none changes the workstation's network.

- **A decision that can destroy data is a pure filter:** raw command output and the host file in, refusals and an ordered list of actions out, as the storage planner and the install guard are. Its rules are unit-tested ([§6](#6-python-unit-tests)), and the bats tests keep only the role's wiring around it.
  - Every plan passes an invariant that works out what must not be touched from the raw outputs alone, never by asking the planner.
  - It is tested with bad observations, not only bad declarations: a command that prints nothing, fails, is missing or isn't in its format must be a refusal. An empty answer read as "nothing there" is how an intact array gets destroyed.
  - A change to the storage planner is also dry-run on every existing host, expecting an empty plan, before the work and after it. It is the only check of new planner code against real hosts.
- **A capture from a real host becomes a fixture before the code is written.** A real install on a mirror has a third array and two signatures on the EFI array's members, which a design taken from the docs missed.
- **Tasks that change a machine run against stubs that answer from a scenario,** a "before" until the first change and an "after" from then on, and record every call. The test asserts the calls and their order ([network-activate](../../mise-tasks/tests/manage-hosts/network-activate)).
- **A playbook runs whole in a fixture repo** whose hosts have TEST-NET addresses (RFC 5737), with a stub `ssh` that plays the server ([install-play-real-run](../../mise-tasks/tests/manage-hosts/install-play-real-run)). A secret it handles is a sentinel that must appear in no output or file.
- **A test of a guard checks which tasks ran,** not only the exit code. A run that stops early can exit 0 having run nothing.
- **A procedure's guards are shell, and are exercised like shell:** against a fake device tree with the disk tools stubbed, in an interactive shell without `set -e`, for each mistyped or empty name. A guard that looks only at the arrays the good drive belongs to passes with the two ids swapped.

### The VM tests

[tests/host-vm/run](../../tests/host-vm/run) (`mise run host-vm`) runs the `host` playbook, and [tests/host-vm/install](../../tests/host-vm/install) (`mise run install-vm`) the `install` playbook, for real against QEMU VMs they start and throw away. Each header says what a run does, its options, what it needs and where a failed run keeps its logs.

- **What a playbook must leave** is one line per expectation: [tests/host-vm/verify](../../tests/host-vm/verify) for the `host` playbook, [tests/host-vm/check-install](../../tests/host-vm/check-install) for the install. A role that sets up something new, or a change to what the kickstart makes, adds its line there, and the fixture gets what the role needs.
- **The host's packages are the tree's own,** built and served to the VM by the run, so a change to the package list is tested before anything is published.
- **For a change that must not alter a host,** such as a refactoring of a role, run `tests/host-vm/run upgrade --base <commit> --no-change`.
- **When a VM test finds a fault in a role,** fix the role. Don't teach the test to accept a task that changes on the second run.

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
- **Code that runs on a host stays Linux:** the probes `autark8s hetzner host` sends over SSH, the Ansible roles, the rescue system's commands. A test that runs such code on this machine skips unless it has Linux: `load linux-only`, then `linux_only "<why>"` (a task loads `../../../tests/scripts/linux-only`) ([tests/scripts/linux-only.bash](../../tests/scripts/linux-only.bash)).
- **Keep decrypted fixture files in memory.** Use a private folder on tmpfs for `XDG_RUNTIME_DIR` on Linux. On macOS let `autark8s` create its RAM disk. [The runtime tests](../../cli/internal/runtimedir/runtimedir_test.go) stub macOS tools. The `macos` job runs `cluster talosconfig` twice on the small fixture to check reuse and cleanup on a real RAM disk.
- **The `macos` job is the only proof on BSD tools:** no local command stands in for a Mac. It runs on pull requests that change the CLI, the small fixture, scripts, tests or tool pins. See the [macOS workflow](../../.github/workflows/macos.yaml) for the exact paths. To run one file of tests on a pushed branch: `gh workflow run macos.yaml --ref <branch> -f tests=<file>.bats` (or `-f tests=mise-tasks/tests/<flow>/<name>`). It has no podman or Docker, so the tests that need one are skipped there, and so is the container part of `talos-validate`.

### Bash pitfalls

- `cmd | grep -q` under `pipefail` fails when `grep` exits early and `cmd` gets SIGPIPE. Read the output into a variable first.
- An EXIT trap can't see a `local` variable once the function has returned. Make the variable global.
- mise shims pick a tool version by the current folder. Load the repository’s `mise env` before moving to a fixture or changing `HOME`.

## 3. OpenTofu module tests

- **The providers are mocked,** so a module test pins the shape of what a module builds, not what a provider does with it. Only a real apply shows the second.
- **A fact found by a real apply goes back into the module test:** an assertion with a comment saying why, and a mock default for any computed attribute the module uses.
- **An empty plan after an apply is a requirement.** After every real apply, `plan -detailed-exitcode` must exit 0, and again after a VM restart.
- **A precondition's `error_message` is evaluated even when its condition holds.** Guard every value it reads, as the condition does, or a null value fails every plan.
- **A test-only root is allowed** when a check needs a module's output without a provider: `tofu/tests/network` and `tofu/tests/render`.

## 4. Writing a check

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

## 5. Adding a test with a change

- **A change that adds a check** adds its file in one of the two folders and its two fixtures in `tests/scripts/check.bats` ([§4](#4-writing-a-check)).
- **A change to a script** adds or extends a test in `tests/scripts/<script>.bats`, and is proven on BSD tools by the pull request's `macos` job.
- **A change to a module** adds an assertion to the module's `tests/*.tftest.hcl`.
- **A change to a filter plugin** of the host collection adds or extends its unit test in `tests/unit/plugins/filter/test_<plugin>.py` ([§6](#6-python-unit-tests)).

## 6. Python unit tests

The host collection's filter plugins decide what the roles do, so each has unit tests in `ansible/ansible_collections/autark8s/host/tests/unit/plugins/filter/`, run by `mise run test-python`.

- **A test gives the function the values it needs,** built in the test from small helpers, not a rendered fixture. Values given directly reach the paths a fixture never does: each refusal, each branch of a plan.
- **One behaviour per test, named for it.** Cases of one behaviour are a `pytest.mark.parametrize` table with `ids`.
- **A test asserts the whole result it is about,** such as the full list of problems or steps, so an extra or a missing item fails it.
- **The coverage report finds untested paths.** It is not a target: a line is covered by a test of what it does, not by a call made to reach it.
- **The script tests keep only what the units can't show:** the role's tasks around a filter, the order of calls to stubbed tools, the playbook's wiring.
