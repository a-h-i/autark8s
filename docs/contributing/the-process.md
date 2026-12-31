# The process

Work on autark8s runs as [Politeia Katachi](https://github.com/a-h-i/claude-plugins/blob/main/design/manifesto.md) describes: a line of stations, three states of work, and a line anyone stops. Read its manifesto first. This page has only what autark8s adds to it.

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

## The line here

| Station  | `Status` on the roadmap     | In this repo                                                                                                           |
| -------- | --------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| Discover | Shaping                     | Ends in the plan's `outline.md`, or in a line in `design/not-doing.md`                                                 |
| Plan     | Ready                       | The plan is one folder, `design/plans/<name>/`. Its `README.md` links the issue that tracks it                         |
| Specify  |                             | The maintainer approves the scenarios                                                                                  |
| Build    | In progress, then In review | Each iteration is one pull request, opened as a draft, with its [live proof](live-proofs.md)                           |
| Review   |                             | Findings are posted on the pull request. A missing live proof is a finding                                             |
| Accept   | Done                        | The maintainer approves and merges. A minor change merges as [merging.md](merging.md) says                             |
| Validate |                             | On a dev build from `main` once merged; only [what needs a published release](cut-a-release.md#1-while-you-work) waits |
| Improve  |                             | A lesson is built in as a check, then a hook, then a page                                                              |

Who merges a change, and what holds before it merges, is in [merging.md](merging.md).

## Engineering practices

How the work at a station is done. Each page is the home of its practice:

| Page                                           | For                                                           |
| ---------------------------------------------- | ------------------------------------------------------------- |
| [changes.md](changes.md)                       | What one change holds, and what is settled before it is built |
| [merging.md](merging.md)                       | Who merges a pull request, and what holds before it merges    |
| [layout.md](layout.md)                         | Where a file goes                                             |
| [testing.md](testing.md)                       | How the platform is tested, and what the tests can't prove    |
| [test-writing-guide.md](test-writing-guide.md) | Writing a test or a check                                     |
| [live-proofs.md](live-proofs.md)               | Proving a change live, and sharing the test rig               |
