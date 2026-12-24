# Decisions

## The comparison

### The test is an adopter's journey, with nothing excused

- **Decided (maintainer, 2026-12-23):** a project goes from the oldest supported version to the latest release, and on to the working tree, with random adopter files, conflicts and the manual steps of each release. Each arrival is reported.
- **Files only (maintainer, 2026-12-23):** what a manual step does on a live cluster, a host or at a DNS provider is left out. It was proven when the release was made.
- **Why:** a comparison of untouched projects needs a list of what `update` leaves to the adopter, and proves neither the merges nor the notes.
- **Rejected:** that comparison with its list of exceptions, `README.md` and `AGENTS.md` among them. Keys made from a seed: checking that secrets exist and decrypt is enough.

### Manual steps are scripts in a folder per version

- **Decided (maintainer, 2026-12-23):** a folder holds a subfolder per version, such as `v0.2.0/`, with numbered scripts such as `01-reconcile-x.sh`. A script is any executable text file, in any language. The journey finds them by itself, and a version without a folder has none.
- **Why:** it is loosely coupled. Notes stay as they are, no note has to bring a script, and nothing is read from a GitHub release.
- **Rejected:** a list that accounts for each note's `Action`. It ties every breaking note to the test. A forgotten script shows in the comparison, when it changes a file the comparison covers.
- **Guards (maintainer, 2026-12-23):** a script that fails, a file that is not executable, or a folder for a version that does not exist fails the journey. The scripts are for the test only; giving them to adopters would be a feature of its own.
- **Accepted gap:** nothing checks that a script does what its note says. Review does.

### Each version is compared with itself

- **Decided (maintainer, 2026-12-23):** a version's `init` is compared with that version's `update`, never the working tree with a tag.
- **Why:** starter files move on after a release, and its snapshot does not.

### Projects start from v0.1

- **Decided (maintainer, 2026-12-23):** the oldest version a compared project comes from is v0.1, stated in one file the test reads.
- **Why:** v0.1 is the oldest supported line.
- **Rejected:** v0.2.0. It would pass today, and leave what its update missed in projects from v0.1.

### The older projects are made by the released CLIs

- **Decided (maintainer, 2026-12-23):** the test downloads a release's archive from GitHub and makes the project with it. HTTPS is enough: no checksum is checked.
- **Why:** it is what the release really writes, and the release gate's comparison needs the same code. The downloads are cached, and the project is made fresh each run: it takes well under a minute, and a cached one would go stale when the script that makes it changes.
- **Rejected:** projects stored in the repository. They work without a network, but are copies someone has to trust and regenerate.
- **Watch:** with no network and no cache the test fails, and says that it could not make the older project.

### The comparison replaces the tests of single merges

- **Decided (maintainer, 2026-12-23):** a test the comparison covers goes. One that covers more, such as an adopter's edit or a conflict, stays.

### `update` raises the versions of the platform's core parts, and no other

- **Decided (maintainer, 2026-12-23):** autark8s bumps what it ships in its artifact, with the release. A version in a project's own files is the adopter's: a starter app such as Forgejo, their own CNPG cluster, anything they deploy. The exception is the platform's core parts there, the Ansible collections and LGTM's `yq` image: `update` raises them to what a new project gets, and never lowers them.
- **Why:** four of those versions changed in the ten days after v0.1.0. A step for each would stop every Renovate bump until someone wrote it.
- **Adding an app needs no change in `update`.**
- **Rejected:** a step written by hand for each bump.
- **Rejected:** raising Forgejo too. It is a starter app, and Flux's image automation, which the component requires, already moves it.
- **Accepted cost:** an adopter who stays on an older version of a core part on purpose is raised at each update.

## The release

### The steps are registered under v0.2.1, on `main`

- **Decided (maintainer, 2026-12-23):** the next release is a patch of v0.2. `main` is merged into `release/v0.2` when it is tagged, so nothing is backported.
- **Watch:** v0.2.1's steps are on `release/v0.2` before the tag, or projects on v0.2.1 never get them. `update` runs them on the way to any later version, so no later snapshot repeats them.
