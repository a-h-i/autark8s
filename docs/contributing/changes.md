# Changes

What one change holds, and what is settled before it is built, for whoever writes or reviews a pull request. [CONTRIBUTING.md](../../CONTRIBUTING.md#commits-and-pull-requests) has its title and description.

Each rule is here with its reason, so that a case the rule did not foresee can still be judged.

## Before adding

- **Look at precedent first.** Before adding an option to a shared module, a component, a helper or a script, read how the platform already does the same thing. Most needs are already met, and a second way of doing one thing is a cost every later reader pays.
- **Search for it.** An agent has no memory of the repository, so what it does not look for it builds again.
- **Stop before a third copy.** Two copies may stay, because a wrong abstraction costs more than duplication. Before a third, compare the real uses with the lead: share them when they hold the same knowledge and change for the same reason, and keep them apart otherwise. The brief names what already exists, and review looks across the repository, not only in the diff. A fake or a helper of the tests is shared from its second use ([the guide](test-writing-guide.md#3-fakes-and-shared-helpers)).
- **Settle what is hard to reverse before building:** a name an adopter's files will carry, such as a setting, a component, a label or a file path. Offer two or three options with what each costs, and ask. An adopter's project keeps the name long after we would have chosen a better one.

## One change

- **One concern per pull request,** small enough to review in a few minutes. The maintainer's attention is what is scarce, and a change that mixes two concerns can't be reverted for one of them.
- **A refactor keeps behaviour.** Flags, messages, files written, objects applied and exit codes stay the same, and every test that covered the code still passes unchanged. A reviewer can then pass it on the tests alone. A refactor that had to change a test's expectation changed behaviour.
- **A fix is its own pull request,** never mixed with a refactor. It names the root cause, by `file:line`, and has a test that fails before the fix and passes after. Without the cause, the fix may only move the fault. Without the failing test, nothing shows it is fixed or keeps it fixed.
- **A version bump, by hand or by Renovate, starts with the release notes** of every version in between. Its pull request lists each breaking change, removal and changed default, with where we use it or what was searched for. When there is none, one line says so. Tests only show what they run; the notes name what else moved.
- **A small improvement is made on the way,** when it neither bloats the change nor takes a long detour. A bad habit found in the code is fixed in passing, never copied or extended. Code in use grows more complex unless work is done against it, and that work keeps the next change cheap.
- **A larger one is filed as work of its own,** also when it is in a part the change does not touch. A flaw that was noticed is never left unsaid.
- **The change that alters a part corrects the pages about it.** A page goes stale in silence.
- **Leave alone what an open pull request touches.** Someone is working there, and the later change pays for the conflict.
- **A change that needs a decision is an issue first:** a redesign, a name an adopter's files carry, a page and the code that disagree where either could be the intent. Building it first spends review on something that may be turned down.

## What we build

**We aim for reproducible builds: building a commit or a tag again gives the same bytes.** This holds for everything we publish: archives, packages and images. Anyone can then check that an artifact came from the source it names, a build that is run again changes nothing, and a difference between two builds always has a cause worth finding.

- **Take the time from the source,** never from the clock: the commit's, or a package's last changelog entry. Tools that know `SOURCE_DATE_EPOCH` read it from there.
- **Leave the machine out:** its name, user, folders and locale, and the order in which it lists files. `go build -trimpath` drops the folders; an archive's files are sorted and get a fixed owner.
- **Pin what goes in,** by version and checksum or by digest. What can't be pinned, such as a distribution's packages in a build image, is named where the build is described.
- **Sign last.** A signature may hold a time, so builds are compared before it.
- **Show it by building twice and comparing,** where that is cheap. The CLI archive packing of [`scripts/build-release`](../../scripts/build-release) with its test, and [`packaging/check-unit`](../../packaging/check-unit), are the examples to follow.

Not every build is there yet. A new one starts this way, and an existing one is brought closer when a change touches it. One that can't be reproduced says why.

## What it says about itself

- **A breaking change says so,** and what the adopter must do. An adopter meets the change at an upgrade, with nobody to ask.
- **Whether a change is breaking is a judgement,** and no list of cases settles it. Weigh three things together:
  - **The effort** it costs an adopter to take the release. A step that `autark8s update` carries out for them costs little.
  - **Documented behaviour** that it takes away or changes. Behaviour no page describes was never offered.
  - **What `autark8s update` can't do for them,** and they must change by hand.
- **In doubt, the maintainer decides,** and that pull request says why.
- **A release note is for adopters only** ([the notes](release-flow.md#2-the-notes-and-scriptsprepare-release)).
- **It says how it was proven live,** or `no` with the reason ([live proofs](live-proofs.md)). Most tests run on fixtures and stubs, and the VM tests in CI cover the install and the host roles only. [testing.md](testing.md) lists what no test shows.
- **It claims no more than its state:** verified, accepted or validated. What failed and what was not checked is said, because the reader decides on it.
