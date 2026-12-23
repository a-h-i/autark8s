# Decisions

## The comparison

### Each version is compared with itself

- **Decided (maintainer, 2026-12-23):** a version's `init` is compared with that version's `update`, never the working tree with a tag.
- **Why:** starter files move on after a release, and its snapshot does not.

### Projects start from v0.1

- **Decided (maintainer, 2026-12-23):** the oldest version a compared project comes from is v0.1, stated in one file the test reads.
- **Why:** v0.1 is the oldest supported line.
- **Rejected:** v0.2.0. It would pass today, and leave what its update missed in projects from v0.1.

### The comparison replaces the tests of single merges

- **Decided (maintainer, 2026-12-23):** a test the comparison covers goes. One that covers more, such as an adopter's edit or a conflict, stays.

## The links

### Starter links stay at `docs/latest/`

- **Decided (maintainer, 2026-12-23):** nothing pins a starter's links to a release.

### The links reach existing projects by replacing the address

- **Proposed (2026-12-23):** a `RenameText` step in v0.3.0's snapshot.
- **Why:** only the old address changes, so an adopter's edit is kept and never stops the update.
- **Rejected:** `Merge`. An edit next to a link would stop the update for a link.
