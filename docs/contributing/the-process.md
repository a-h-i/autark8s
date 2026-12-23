# The process

How a piece of work moves through autark8s, from an idea to an outcome someone has seen, for the people and the agents who do it. It follows [Politeia Katachi](https://github.com/a-h-i/claude-plugins/blob/main/design/manifesto.md), which has the reasons behind each rule here.

## What it is built around

- **The maintainer's attention is what is scarce.** Code, rework and agents are not. Every rule here spends attention where it counts: on what is wanted, on the choices that are costly to reverse, and on what the work could not show.
- **Outcome comes before output.** A merged change counts for nothing until what it was meant to cause has been seen.
- **Work starts because an outcome asks for it,** never because someone is free.

## What is planned

Each question has one home:

| Question                                                      | Where                                                                     |
| ------------------------------------------------------------- | ------------------------------------------------------------------------- |
| Why: the outcomes autark8s works toward, and each item's aim  | [autark8s.org/vision](https://autark8s.org/vision/)                       |
| How: the design of a piece of work before it is built         | `design/plans/<name>/`, one folder per plan                               |
| What and when: what is planned, in which order, and its state | [the Autark8s Roadmap project](https://github.com/users/a-h-i/projects/2) |

- **A milestone** is an outcome, such as `M2 · Try it on a workstation`, not a version. The vision page says what it means and which items it needs. The GitHub milestone of the same name holds the issues that reach it: closing it marks it shipped on the vision page.
- **An item** on the vision page is an issue. Its sub-issues are the steps, each filed under the milestone it serves.
- **The project's fields:** `Status` moves Idea, Shaping, Ready, In progress, In review, Done. `Initiative` groups the items under the vision page's four initiatives.
- **Shipped** on the vision page comes from the issue: an item has shipped when its issue is closed as completed. Close a dropped one as not planned.

## The states of work

A piece of work is in one of three states, and a message about it claims no more than its state:

| State     | Means                                                           |
| --------- | --------------------------------------------------------------- |
| Verified  | Its checks are green and its live proof ran                     |
| Accepted  | It is merged, with the maintainer's approval unless it is minor |
| Validated | The outcome it was built for has been seen                      |

## The line

Work runs as a line of stations. Each station moves the item's `Status` on the roadmap.

| Station     | What happens                                                                                                          | It ends in                                                                                         | `Status`               |
| ----------- | --------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- | ---------------------- |
| 1. Discover | What is wanted and why is settled with the maintainer                                                                 | The plan's `outline.md`, which says how we will know it worked, or a line in `design/not-doing.md` | Shaping                |
| 2. Plan     | The goals, the architecture and the choices that are costly to reverse are written down                               | `design.md`, on about a page, and `decisions.md`, approved by the maintainer                       | Ready                  |
| 3. Specify  | Just before an iteration is built, someone who will not build it writes its behaviour as scenarios: given, when, then | Scenarios the maintainer approved                                                                  |                        |
| 4. Build    | Each iteration is one pull request, opened as a draft, with the live proof it names                                   | Verified work                                                                                      | In progress, In review |
| 5. Review   | One loop for every finding, whoever raised it                                                                         | No finding left open                                                                               |                        |
| 6. Accept   | The maintainer sees what the iteration does, what failed and what was not checked                                     | A merge                                                                                            | Done                   |
| 7. Validate | After the release, someone looks at what the outline said would show it worked                                        | A validated outcome, or a return to Discover                                                       |                        |
| 8. Improve  | What cost attention twice is built in                                                                                 | A check, a hook, or a page                                                                         |                        |

- **Specify:** the scenarios' tests are not the builder's to change. A builder who thinks a scenario is wrong stops the line.
- **Review:**
  - A missing live proof is a finding.
  - Whoever built it answers each finding. A reply that says fixed names the check and its result at that commit.
  - A finding that changes a decision reopens that decision before the work goes on.
- **Accept:** a minor change, after which nothing an adopter runs or relies on behaves differently, can merge without the maintainer's approval. A change to these rules or to what enforces them never can: `CONTRIBUTING.md`, `AGENTS.md`, `SECURITY.md`, `.github/`, `.agents/`, `.claude/`, `mise.toml`, the hooks, and what a release signs or publishes.
- **Validate:** until the outcome is seen, the plan's `README.md` stays, with what is waiting to be seen.
- **Improve:** a lesson goes in at the highest place that can hold it: a check, then a hook, then a page.

## Stopping the line

Anyone stops the line. Whoever finds the plan wrong, a check that cannot be passed honestly, or a risk nobody named, stops and says so.

- **A raised problem is a good result.** It costs least where it is found.
- **A check is never weakened to get past it.** Neither is a test: a fake added so that a test passes is a weakened check.

## Where the work is kept

A plan is one folder, `design/plans/<name>/`, and its `README.md` links the issue that tracks it.

| File           | Holds                                                                  |
| -------------- | ---------------------------------------------------------------------- |
| `outline.md`   | What is wanted, why, and how we will know it worked                    |
| `design.md`    | The goals, the architecture and the choices that are costly to reverse |
| `decisions.md` | The decisions, each with its reason                                    |
| `findings.md`  | What each spike found, with its source                                 |
| `work/`        | Ledgers, reports and review lists. It is not committed                 |

A spike answers a question the plan needs. Nothing it builds ships as it is.

## Engineering practices

How the work at a station is done. Each page is the home of its practice:

| Page                                           | For                                                        |
| ---------------------------------------------- | ---------------------------------------------------------- |
| [layout.md](layout.md)                         | Where a file goes                                          |
| [testing.md](testing.md)                       | How the platform is tested, and what the tests can't prove |
| [test-writing-guide.md](test-writing-guide.md) | Writing a test or a check                                  |
| [live-proofs.md](live-proofs.md)               | Proving a change live, and sharing the test rig            |
