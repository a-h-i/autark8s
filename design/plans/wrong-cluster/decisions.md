# Decisions

## The folder

### The project's folder tells two projects apart

- **Decided (maintainer, 2026-12-23):** the project's folder, not its repository's address.
- **Why:** two checkouts of one repository, such as a worktree, must not share the files either.

### The project's name and the hash of its path are two levels

- **Decided (maintainer, 2026-12-24):** `<runtime folder>/autark8s/<project-name>/<path-hash>/<cluster name>/<thing>`.
- **Why:** the name can be read, the hash tells apart, and neither needs an exception for any path ([run](findings.md#the-chosen-shape)).
- **Rejected:**
  - The path escaped with `\`, as `systemd-escape --path` writes it: `iso.tf:17` loses the backslash, so any path with a `-` creates no VM until the module changes; a long path needs a rule of its own, since a name ends at 255 bytes.
  - The path escaped with `%`: the same rule for a long path.
  - The path as nested folders: a `:`, a comma, a space or a `;` in it breaks `kubectl`, Helm or the module's shell command, and one project can lie inside another's folder.
  - A hash alone: nobody can read whose it is.
  - The name and the hash joined by a dash in one level: the maintainer chose two levels.

### The sign-in kubeconfig has the same shape

- **Decided (maintainer, 2026-12-24):** `cluster kubeconfig --oidc` gets the same levels under `~/.config/autark8s/`, in the same iteration.
- **Why:** it has the same fault, and its file does not expire.
- **Rejected:** leaving it for later. Adopters would change their shells twice.

## The pages

### No workaround before the fix ships

- **Decided (maintainer, 2026-12-23):** no runbook or guide gets one for #1065. The `export KUBECONFIG=/dev/null` lines for #1061 stay until its fix.

## Scope

### #1065 and #1061 are separate iterations

- **Decided (maintainer, 2026-12-23):** #1065 first, then #1061, after the primary work of `design/plans/control-plane-move`. This plan does not design #1061.

### #1065 is two iterations, the command first

- **Decided (maintainer, 2026-12-24):** the command and the pages first, then the folder's new levels.
- **Why:** the change to where admin credentials are written is then small, and no page changes with it.
- **Rejected:** one pull request for both. The new levels before the pages: their snapshot step would write into a folder that is not there.

## The update

### Update rewrites the description of `build_dir`

- **Decided (lead, 2026-12-24):** a v0.2.1 step rewrites the line as the starter wrote it, in each cluster's `main.tf`, and leaves an edited one. It replaces the call that `update` leaves it as it is.
- **Why:** the update journey (#1169) landed after the plan was approved, and fails when an updated project differs from a new one ([section 3](../../../docs/contributing/update-journey.md#3-when-it-fails)).
- **Rejected:** the old text back in the starter. Every new project would spell the folder.

## The proof

### Unit tests show it, and no live run

- **Decided (maintainer, 2026-12-24):** "This is a kind of change that only needs tight unit tests, no need for mocks fixtures or live runs." It covers both iterations, which say `Proven live: no` with this reason.
- **The call to `base` is swapped in the test (maintainer, 2026-12-24):** `Cluster` goes on calling `base` and doing the computation, and the test's own function answers the call. Iteration 1 computes nothing new and has no test.
- **Why:** the fault is which folder a path names, and one place names it. More would be busy work taken for diligence.
- **Rejected:** a test on the built command with a stub `talosctl` and two fixture projects; the `restore` and `lost3` stages; a live run with one or two clusters; a second function that takes the runtime folder as an argument, for the test to call.

## The release

### A `Fixed` note in the next v0.2 patch

- **Decided (maintainer, 2026-12-24):** with the upgrade steps in the note.
- **Why:** a patch may ask of an adopter "a step in the notes" ([release branches](../../../docs/contributing/release-flow.md#7-release-branches)), and running a command again or moving a snapshot is one.
- **Rejected:** `Breaking` in v0.3.0. Adopters would keep the fault until then.
- **The backport to v0.2 is the maintainer's, by hand (maintainer, 2026-12-24).**
