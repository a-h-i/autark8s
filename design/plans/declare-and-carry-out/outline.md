# Outline

Status: approved 2027-01-01

- **Why:** some commands change only what the project states, others also write the generated files, and each does it its own way. The same change shows other warnings depending on the command ([#1584](https://github.com/a-h-i/autark8s/issues/1584)). A bug or a security fault is fixed in one of them and stays in the next, and an adopter can't expect of one command what they learned from another.
- **What changes:**
  - **One kind of command declares.** It changes `autark8s.yaml`, the topology, or a secret that only a person can give, and nothing that follows from them.
  - **The other kind carries out.** It chooses strategies, such as `cluster sync`, `cluster upgrade`, `cluster bootstrap`, `host configure` and `host install`. The plan, its warnings, `--verbose` and `--trace` are the same everywhere, since they come from the strategies.
  - **One command brings the whole project in line,** its hosts and its clusters ([#443](https://github.com/a-h-i/autark8s/issues/443)).
- **How we'll know:** no command prints a warning of its own about a change that a strategy makes, and a new warning reaches every command without an edit to one. Nobody has to read which commands also write files.
- **Demo moment:** `autark8s observability set` shows what a sync would then do to each cluster, its warnings included, and writes `autark8s.yaml` alone. One sync of the project does it.
- **First version:** the certificate issuers of a cluster, by command ([#1676](https://github.com/a-h-i/autark8s/issues/1676)). It is about one cluster, so it needs no sync of the whole project.
- **Not doing:**
  - A state of the project-wide sync. It reads everything again, and running it again goes on.
  - Commands that state no result, such as restoring a snapshot, as part of a sync.
- **Costly choices:** commands that write generated files today stop doing so, which every adopter has to know. The reasons are in [decisions.md](decisions.md).
- **Assuming:** the project-wide sync takes one cluster after the other.

## The order

1. **The host commands get switches of their own,** and stop passing arguments to Ansible. This waits for nothing.
2. **The certificate issuers by command,** for a v0.3 patch. It waits until the strategies return their warnings.
3. **The project-wide sync and the `observability` commands,** once `cluster sync` has the hosts and the bootstrap as steps.
4. **The other commands that write generated files:** `cluster signal`, `cluster component`, `cluster dns`, `cluster add`, `repo` and `host add`.

v0.3.0 waits for none of them.
