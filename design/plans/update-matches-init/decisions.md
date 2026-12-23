# Decisions

## The comparison

### The test is an adopter's journey, with nothing excused

- **Decided (maintainer, 2026-12-23):** a project goes from the oldest supported version to the latest release, and on to the working tree, with random adopter files, conflicts and the manual steps of each release. Each arrival is reported.
- **Files only (maintainer, 2026-12-23):** what a manual step does on a live cluster, a host or at a DNS provider is left out. It was proven when the release was made.
- **Why:** a comparison of untouched projects needs a list of what `update` leaves to the adopter, and proves neither the merges nor the notes.
- **Rejected:** that comparison with its list of exceptions, `README.md` and `AGENTS.md` among them. Keys made from a seed: checking that secrets exist and decrypt is enough.

### Each version is compared with itself

- **Decided (maintainer, 2026-12-23):** a version's `init` is compared with that version's `update`, never the working tree with a tag.
- **Why:** starter files move on after a release, and its snapshot does not.

### Projects start from v0.1

- **Decided (maintainer, 2026-12-23):** the oldest version a compared project comes from is v0.1, stated in one file the test reads.
- **Why:** v0.1 is the oldest supported line.
- **Rejected:** v0.2.0. It would pass today, and leave what its update missed in projects from v0.1.

### The older projects are made by the released CLIs

- **Decided (maintainer, 2026-12-23):** the test downloads a release's archive from GitHub and makes the project with it. HTTPS is enough: no checksum is checked.
- **Why:** it is what the release really writes, and the release gate's comparison needs the same code. A project takes 6 to 8 seconds, and is cached by version, since a release's output does not change.
- **Rejected:** projects stored in the repository. They work without a network, but are copies someone has to trust and regenerate.
- **Watch:** with no network and no cache the test fails, and says that it could not make the older project.

### The comparison replaces the tests of single merges

- **Decided (maintainer, 2026-12-23):** a test the comparison covers goes. One that covers more, such as an adopter's edit or a conflict, stays.

### `update` raises the versions a starter pins

- **Decided (maintainer, 2026-12-23):** `update` raises the Ansible collections and the `yq` image in a project's own files to what a new project gets, and never lowers them.
- **Why:** five starter versions changed in the ten days after v0.1.0. A step for each would stop every Renovate bump until someone wrote it.
- **Rejected:** a step written by hand for each bump.
- **Accepted cost:** an adopter who stays on an older version on purpose is raised at each update.

## The release

### The steps are registered under v0.2.1, on `main`

- **Decided (maintainer, 2026-12-23):** the next release is a patch of v0.2. `main` is merged into `release/v0.2` when it is tagged, so nothing is backported.
- **Watch:** an update to a newer minor skips a patch whose commit is not on `main`. A fast-forward keeps the tag's commit on `main`; after a merge commit, v0.3.0's snapshot has to repeat v0.2.1's steps.
