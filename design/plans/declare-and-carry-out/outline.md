# Outline

Status: approved 2027-01-01

- **Why:** some commands change only what the project states, others also write the generated files, and each does it its own way. The same change shows other warnings depending on the command ([#1584](https://github.com/a-h-i/autark8s/issues/1584)). A bug or a security fault is fixed in one of them and stays in the next, and an adopter can't expect of one command what they learned from another.
- **What changes:**
  - **One kind of command declares.** It changes `autark8s.yaml`, the topology, or a secret that only a person can give, and nothing that follows from them.
  - **The other kind carries out.** It chooses strategies, such as `cluster sync`, `cluster upgrade`, `cluster bootstrap`, `host configure` and `host install`. The plan, its warnings, `--verbose` and `--trace` are the same everywhere, since they come from the strategies.
  - **One command brings the whole project in line,** its hosts and its clusters ([#443](https://github.com/a-h-i/autark8s/issues/443)).
- **How we'll know:** no command prints a warning of its own about a change that a strategy makes, and a new warning reaches every command without an edit to one. Nobody has to read which commands also write files.
- **Demo moment:** `autark8s cluster signal add` changes the topology alone and names the sync to run. That sync shows what follows, with every warning, and does it.
- **First version:** `cluster signal`. It is about one cluster, and a sync writes its files already.
- **Not doing:**
  - A state of the project-wide sync. It reads everything again, and running it again goes on.
  - Commands that state no result, such as restoring a snapshot, as part of a sync.
- **Costly choices:** commands that write generated files today stop doing so, which every adopter has to know. The reasons are in [decisions.md](decisions.md).
- **Assuming:** the project-wide sync takes one cluster after the other.

## What v0.3.0 holds

Every command a newcomer runs works its final way in v0.3.0: those of the quickstart and the tutorials, of observability, and of a cluster's certificate issuers. The rest can follow in patches. The list is closed: something new gets in only when a newcomer meets it, and fixing it later would change how a command behaves.

| In v0.3.0                                                                                                                                         | Later                                                                                |
| ------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| [`cluster sync`](../cluster-sync/README.md), its iterations 3 to 7                                                                                | The sync of the whole project ([#443](https://github.com/a-h-i/autark8s/issues/443)) |
| `cluster signal`, `cluster dns`, `cluster component`, `cluster add`, `host add`, the six commands of `observability`, and `repo set` declare only | `host install` in the shared plan                                                    |
| The certificate issuers by command ([#1676](https://github.com/a-h-i/autark8s/issues/1676))                                                       | Rare jobs, such as replacing a drive                                                 |
| The host commands have switches of their own, and pass no arguments to Ansible                                                                    |                                                                                      |

## The order

1. **The host commands' switches.** They wait for nothing.
2. **`cluster signal`** comes first of the commands that declare. It waits for the plan made of parts ([#2415](https://github.com/a-h-i/autark8s/pull/2415)).
3. **`cluster dns`, `cluster component`, `host add`, `cluster add`, `observability`** (`set`, `unset`, `retention set`, `retention unset`, `slack add`, `slack remove`) and the certificate issuers. In a project of several clusters, `observability set` ends with the syncs to run.
4. **`repo set`, last:** the sync first has to write `repo-vars.yaml`, and to bring new Git host keys to a cluster.
