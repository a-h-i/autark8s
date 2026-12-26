# Decisions

## The declaration

### One declaration per argument

- **Decided (maintainer, 2026-12-26):** a command declares once, through shared code, what each positional argument names. The usage text, the check that the name exists and the completion follow from it, and the check and the completion use the same lister.
- **Worth knowing:** for clusters the check through the lister refuses nothing new. `topology.ReadCluster`, which the commands call already, opens the file the lister finds. The shared check starts to pay with hosts.

### It says how many names

- **Decided (maintainer, 2026-12-26):** one name, or one or more: `host configure` takes several hosts.

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`. Not now.

### The refusal and the argument counts stay as they are

- **Decided (plan, 2026-12-26):** an unlisted name is refused with `topology.ReadCluster`'s error, `open` and `cluster tofu` still read the cluster's file, and each command keeps its `Args`.
- **Why:** nothing an adopter types, or a script matches, may change in a patch release.
- **Rejected:** taking the lister's yes as enough. In the spike `cluster runtime-folder` then succeeded on a file that is not valid YAML, and `cluster talosconfig` blamed missing Talos secrets.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The first is the shared base and cluster names

- **Decided (maintainer, 2026-12-26):** hosts, nodes, flag values and the rest are later iterations.

### Delivery goes through mise

- **Decided (maintainer, 2026-12-26):** completion reaches the adopter through mise's own completion support, as an iteration of its own. Its design waits for a spike.
