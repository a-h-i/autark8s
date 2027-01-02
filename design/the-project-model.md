# The project model

How autark8s turns the files of a project into hosts and clusters. The CLI and the checks are built to this model, and a new command or check is judged by it.

## Three kinds of thing

A project holds three kinds of thing. Put in logical terms, the files you write are the axioms, and everything else is entailed by them.

1. **What you state.** The facts of your project: the hosts, clusters, VMs and their disks in `topology/`, the settings in `autark8s.yaml`, and the secrets. You write them by hand, or a command writes them as you could have by hand. A strict schema checks every one.
2. **What follows.** Files derived from what you state, such as a cluster's `cluster-vars.yaml` and `lb-pools.yaml`, its TopoLVM storage classes, and the recipients in `.sops.yaml`.
   - A command writes them, the same way every time, and nobody edits them.
   - A check fails when one no longer matches what you state.
   - When a fact goes, what followed from it goes too.
3. **What acts.** Changes to live hosts and clusters: installing a host, setting it up, applying a cluster's OpenTofu.
   - The dry run shows what would change.
   - `--apply` makes the change, or the yes you give at the prompt.

## What follows from the model

- **A changed project is run again, not repaired.** Edit what you state, then run the command again: it derives the files from the new facts and shows what would change on the hosts and clusters.
- **A command that makes a thing makes all of it.** Every file a new host or cluster needs is written in one run, not in several commands that each write a part.
- **Commands and hand edits work side by side.** A command reads what a person wrote and writes only what a person could have written. The schema is the contract between them.
- **A command is refused for a fault in what it uses, and warns about the rest** in one line that points at `autark8s check`, which lists every fault. The sections below say what each command uses. A fault in a file's shape is named by its file and field, not its line: the position of every value would have to be carried through the schema check.
  - **Rejected:** every command checking the whole project first, where one unrelated mistake stops all work, the repair of it included; and a flag that skips the checks, which says nothing about what is still checked.
- **Your own files stay yours.** What a command derives goes in a file of its own, not into a file you edit, so running it again never touches your changes.
- **A derived file is in a folder named `generated/`.** A choice, so that a folder's name says who writes it: under `kubernetes/`, a command writes everything in a `generated/` folder and nothing beside one, and you write the rest.
  - **Where:** `generated/` sits in the folder whose kustomization lists it, as one entry: `kubernetes/settings/generated/`, `kubernetes/<cluster>/generated/`, `kubernetes/<cluster>/<layer>/generated/`.
  - **Header:** each file starts with a line naming the command that writes it and the files it comes from.
  - **A new derived file follows this.** A file whose reader fixes its place, as sops does for `.sops.yaml`, stays where that reader looks.
  - **Still beside your files:** `repo-vars.yaml` in `kubernetes/settings/`, a cluster's `cluster-vars.yaml` and `lb-pools.yaml`, the `adi-bridge-tsig.sops.yaml` files, and the trusted roots' lines in `components:` of your kustomizations. Each moves with the next change to its part, as a step of `autark8s update`.
- **A release reaches your files as a merge, one release at a time.** `autark8s update` changes only what each release needs. A file you may have edited is merged three ways, never written again whole, so your edits stay and a conflict stops for you to settle. Releases are taken in turn, because each one's snapshot is written against the files of the release before it. The target release's CLI does the work, so every snapshot up to the target is there.
- **A file that autark8s rewrites comes out with LF line ends.** CRLF is read as LF first, so a change works the same on both, and `autark8s update` names each file it converted in one line. The other commands write LF too, and don't print that line yet. A file that is only read, or that a merge leaves as it is, keeps its line ends.

  Known limits of `update`: it finds the files with CRLF through git, so it converts a provider lock that git ignores, or a file that also has a lone CR, without the line. `--abort` can't bring back an ignored file. With git's `core.autocrlf=true` it can leave a converted file with LF, which git takes as unchanged.

- **Whoever has the file bumps the version.** A project with Forgejo:

  | What                                                 | Where                                        | Who bumps it                       |
  | ---------------------------------------------------- | -------------------------------------------- | ---------------------------------- |
  | The CloudNativePG operator                           | autark8s's artifact                          | autark8s, with each release        |
  | Forgejo's chart                                      | autark8s's artifact                          | autark8s, with each release        |
  | Forgejo's version                                    | your `apps/forgejo/image-patch.yaml`         | you, or your Flux image automation |
  | The database's PostgreSQL version, size and settings | your `apps/forgejo/db-postgres/cluster.yaml` | you                                |

  Three core parts of the platform are in your files too: the Ansible collections, LGTM's `yq` image and the providers of the OpenTofu modules. `update` sets the providers to the versions the modules take. It raises the other two when they are older than a new project's, and never lowers them. The collections come from their GitHub repositories, each at the commit of a release, so that an install needs no Ansible Galaxy.

- **One rule for a destructive step.** The dry run names it, and `--apply` runs it, nothing more: no typed name, no second force flag.
- **Plain files throughout.** What you state and what follows are files for standard tools, and nothing in them needs a service of ours ([Principles](../README.md#principles)).

## Names of clusters, hosts and vSwitches

A cluster, a host and a vSwitch are each a file under `topology/`, and the file name is its name. One rule in `cli/internal/topology/` says what that name may be, and every command that takes one asks it. `host capacity` and the shell checks read the files on their own, and don't.

- **The grammar** is lower-case letters, digits and dashes, starting with a letter. The three schemas hold the same pattern, as does the project schema for the keys of `clusters`, and tests run names through both.
- **Nine names are reserved,** the same for all three kinds: `all`, `ungrouped`, `localhost`, `host`, `hosts`, `cluster`, `clusters`, `vswitch` and `vswitches`. The commands and Ansible use these words for every host, cluster or vSwitch, or for the workstation, so none can also be one thing's name. A host in a group's name can lose its variables to the group, leaving SSH to resolve `ungrouped` without the configured address. The names are refused in files that exist too. The list stands beside the grammar, and the schemas hold it where they hold the name of a host, a cluster or a vSwitch.
  - **The cost:** one such file stops the commands that read its folder, and neither a cluster that runs under one of the names nor a host that runs VMs can be renamed in place: OpenTofu keys a host's VMs by its name, and would delete and remake them.
  - **Rejected:** a list for each kind, which leaves a person to learn which word is free where.
- **A `name` is what YAML resolves it to,** and it must be a string: an alias is followed, and a bare `true` or `null` is no string, so the starters quote those.
- **A scalar value of these files has no tag but a plain type's,** such as `!!str`. One such as `!!binary` is refused with its line, because its text in the file is not what it stands for, and a command could match on the one and change the other. A custom tag on a list or a mapping is not examined.
- **A file's `name` is its file name.** A file that says another, or none, is refused where a command takes a fact from it, also by `host pull` and `host remove`. Either name may be the wrong one, so a person corrects it.
- **A bad name is refused before the file is read,** and before any host, cluster or provider is asked.
- **The name is checked apart from the file's shape.** `host pull` and `host remove` work on a host file with a misspelt `region`, and still refuse a wrong name.
- **A command that takes a fact from every file of a folder refuses a wrong name in any of them,** as `cluster add` does for the cluster IDs: it can't tell whose fact it is. The cost is that one such file stops it. Listing the file names goes on.
- **What shows a wrong name without stopping:** `cluster signal list` and `hetzner host list` give it a `broken` row. Tab offers a bad name, and skips a file whose VMs it would have to read.
- **`check` lists every failure of such a file,** the name first. Every other command prints the name alone.
- **`host remove` checks every name it knows before it reads any state:** the grammar of the host, the clusters and the destinations, then what each file says, in that order. A destination typed at the prompt is checked when it is typed. Room is worked out from the checked files of the destinations alone, so a second file that claims a destination's name has no part.
- **A cluster that runs under a refused name can't be renamed in place:** the name is in its folders, secrets, VMs and state. `update` renames nothing. `autark8s tofu clusters/<name>` still opens its root, because OpenTofu roots keep a rule of their own, as admins, patches, node pools and VMs do.
- **`cluster add` refuses ten more names, at creation only.** A running cluster can't be renamed, and the name rule is asked for every file, so a refusal there could stop work on the project's other clusters. This is the one place where a name is judged otherwise when it is made than when it is read.
  - `true`, `false`, `null`, `yes`, `no`, `on`, `off`, `y` and `n`: the platform's manifests take the name by substitution, as in `cluster: ${CLUSTER_NAME}`, and YAML reads those as no string, however the starters quote them.
  - `autark8s`: `kubernetes/autark8s/` is where Flux lays the platform's files, so the tree of no cluster could be laid out.
  - **Rejected:** quoting in the platform's manifests, which costs a change to every manifest that takes the name whole, for names nobody has asked for; and quoting in the starters only, which leaves `cluster add true` failing `check`.
- **Rejected:** a check at the command line, which internal callers would bypass; a rename step in `update`, which can't change the names of VMs that run; a typed name in every signature, for a rule that one lookup holds.

### Where `autark8s.yaml` names a cluster

`observability.ingest.cluster` and the keys of `clusters` follow the same rule. The ingest's cluster starts the ingest's default address, so it must also be a part of a host name: at most 63 characters, ending in a letter or a digit. A cluster it names need not exist yet. The rule, its words and the way out are in `topology`, and `project` asks for them.

- **A bad ingest name stops every command that reads the ingest,** with the way out: `observability set` or `observability unset`. `set` checks the new name, and `update` checks an ingest it has to state itself, which it stops on where the name or the address can't be one.
- **An empty ingest cluster is corrected by hand,** and the message says so: `set` and `unset` refuse the file's shape.
- **`observability set` and `unset` don't judge the old name,** which they replace, and print it quoted when it could act on a terminal. They still check the old `url`, since they print the address and a refused one could hold a password.
- **A bad key under `clusters` stops no command, only `check`.** A refusal would stop someone who is taking an admin's access away, for a key that harms nothing. Renaming the key alone would leave the cluster's secrets without their rule in `.sops.yaml`, so its line says to edit only a stray key.
- **`update` reads the stated ingest strictly.** v0.2.3 states none, so only the name it finds itself can be bad.
- **`check` gives the key, the rule and the way out,** one line for each bad name. **Rejected:** the schema's own lines, which give neither the rule nor the way out.
- **`set` takes `hosts`, `autark8s` and the nine names YAML can misread,** which `cluster add` refuses at creation only: a cluster may have such a name already, and telling the two apart is a rule for names nobody has asked for.

## Files the commands start

`cluster add`, `host add` and `vswitch add` write files from templates, for the adopter to own.

- **A text is written as text.** A place in a YAML starter that takes a person's or a provider's text goes through `YAMLText` (`cli/internal/project/yamltext.go`): bare where it reads back the same, quoted where YAML would take it for something else, or where a YAML 1.1 reader would not read it. A host's MAC and its drives' models are always quoted instead. A new place or starter needs its case in `TestTheStartersWriteATextAsAString`. The OpenTofu starters don't have this.
- **A topology file that fails its schema is not written,** and no secret is made for it.
- **`host add` makes no secret.** `host install` makes the host's passphrase anew on every real run, and the hosts' password where there is none.
- **`cluster add` checks what it uses before it verifies an artifact or makes a secret.** It takes the new cluster from the facade as `cluster sync` takes one that is there, with [`Cluster.Resolve`](#how-a-clusters-commands-read-and-write-its-files), while its topology file is still in memory. In `autark8s.yaml` it uses `admins`, `clusters` and `state` too: an unknown field at the top, or a fault in a section it uses, stops it. A bad name under `clusters` does not.
- **`cluster add` plans the files that follow from the topology after it has made its secrets and written.** A refusal there, such as a list of the ingest's users that no key here opens, is taken back by the undo, and the secrets are never used.
  - **Rejected:** planning them first, which needs a temporary copy of the project, or a change to every function that reads it.
- **The settings are replaced only if they are still the text the command planned from.** It compares right before it replaces them, so an edit saved after that is not noticed, and a failure later in the run can still undo it. A file under `topology/` that it planned from and that changed since stops it too.

## How the settings are changed

`admin`, `repo`, `observability`, `secret sync`, `dns`, `cluster add`, `cluster sync`, `cluster signal`, `cluster issuer`, `cluster dns`, `cluster component add` (for a component that needs LGTM), `cluster snapshot take`, `host` plays and the Ansible inventory generator take `autark8s.yaml` from the facade, `cli/internal/model`, as `Settings`. Those that change a setting, such as `admin add` and `dns zone add`, change it in memory and save it; `observability retention` saves it with the files that follow. `admin add --age` and `admin remove` save with the secrets: the file, then `.sops.yaml` and the re-encryption.

- **A command is refused for a fault in the sections it uses,** before its first write. The keys are `admins` and `clusters`, since every secret is encrypted to both.
- **A field at the top of the file that the schema does not know refuses these commands.** It could be any section, misspelt: with `admns:` for `admins:`, `admin add` would lock the other admins out, and with `clustrs:` for `clusters:`, `secret sync` would drop the clusters' rules from `.sops.yaml`.
- **Two repairs go past such a field:** `admin remove` and `repo set`. `admin remove` saves the removal and then refuses to touch `.sops.yaml` or a secret, naming the field. That is its one refusal after a write: access is taken out of the file first, and `secret sync` finishes once the field is corrected.
- **`observability unset` is no such repair.** It refuses the field as `set` does, before any write: it writes the files of every cluster from the settings, and a misspelt section could be one of those.
- **A fault in a section the command does not use only warns,** in one line on stderr. `repo host-keys` with nothing to renew, with `--check` or for an HTTPS repository, and `repo set` with nothing to change, end before it.
- **A repair does not judge what it replaces or takes out:** `admin remove` the admin, `repo set` the old URL.
- **The file is written anew** by the YAML layer, so its spacing and comments may change, and only while it is the text that was read.
  - **Rejected:** keeping every untouched line as it was. It needs rules for which comment belongs to an entry that goes, and a refusal of each layout they don't cover.

## Clusters on a vSwitch

`vswitch cluster add` and `remove` edit `clusters` in one vSwitch file, in place of a hand edit. They reach no server and no provider. Both write at once, with no `--apply`, since only a file changes.

- **`add` refuses what `vswitch add --cluster` refuses,** in the same words and order: each name for its grammar and for being named twice, then that the project has each cluster, then that none is on another vSwitch. Both take that last decision from `topology`.
- **A bad name gets the words of [the name rule](#names-of-clusters-hosts-and-vswitches),** and a cluster file that says another name stops `add`.
- **`remove` repairs, so it reads the file it edits alone.** It checks each name's grammar and opens no cluster file, so it takes off a cluster that is on two vSwitches, or one the project no longer has. A broken file elsewhere doesn't stop it.
- **A name that changes nothing is named, and the command succeeds:** on the vSwitch already for `add`, not on it for `remove`. So a mistyped name shows only in that line.
- **A removed cluster's public addresses are printed,** with the `cluster sync` that takes them out of its files. An address that isn't an IPv4 address with a prefix from 0 to 32 is refused, unprinted.
- **Removing the last cluster is allowed** and leaves `clusters: {}`. The next `hetzner vswitch sync --apply` then disconnects every server, and its preview warns. A refusal without a flag would stand in the way of `hetzner vswitch delete`.
- **The next step names both ways without a `provider_id`:** the provider, or at Hetzner the sync. A new vSwitch at Hetzner has no ID until its first sync makes it, and one made by hand in Robot would then be refused by `sync`.

`vswitch address add` and `remove` change one listed cluster's blocks, and `vswitch add --subnet` writes a new vSwitch's subnets, in the order typed.

- **A block is given as `<address>/<prefix>`,** and a bare address is `/32`.
- **`add` judges the blocks it adds,** beside every block in the file, and not those the cluster has. One it has is named and left.
- **`remove` repairs:** it takes out exactly the blocks named without judging them, and refuses them all when the cluster lacks one. It does not use the subnets.

### The address rules

Both the CLI and the OpenTofu module hold [rules A1 to A8](../docs/project/topology.md), so a wrong address is refused where it is typed and by `autark8s check`, and a direct `autark8s tofu` run stays guarded.

- **`topology` holds the Go rules; the facade and `check` apply them.** No rule sits in the commands or in `cli/internal/hetzner`. `net/netip` parses and compares; there is no package for addresses.
  - **Rejected:** rules only in Go, which leaves a direct OpenTofu run unguarded; and `check` asking the module, which needs an initialised root.
- **The module's fixtures hold the two together:** `check` judges their vSwitch files in the CLI's tests.
- **A subnet's mask is 24 to 30.** A /30 leaves one address for a cluster beside its gateway. In a /31 or /32 the gateway is always the network or broadcast address. 24 catches a typing error such as 16.
- **A vSwitch needs no subnet.** It is then a private network, and its clusters have no public address.
- **A repair is not judged:** both `remove` commands work on a file that breaks a rule, and `hetzner vswitch status` only looks.
- **`hetzner vswitch sync` judges Robot's subnets and the file's blocks before it changes either side.** The file's own subnets are not judged, since they are replaced: it repairs one that breaks a rule, and refuses only what the schema does not take.

### How the vSwitch file is written

Every command that reads or changes a vSwitch file takes it from the facade, `cli/internal/model`, changes it in memory and saves it. Only `hetzner vswitch sync` sets the network and binds a `provider_id`. The file is replaced or deleted only while it is the one that was read, and `cluster add`, `sync` and `delete` also refuse when a file they decided from has changed. For the cluster and host files that `sync` reads, the guard is on its next step at Robot and not on the save: a vSwitch that Robot has just made gets its ID saved in any case.

- **The file is written anew** by the YAML layer, `cli/internal/yamledit`: the comment of a single value it replaces stays, and nothing is promised about spacing, blank lines or other comments.
- **The rules are `topology`'s.** A fault in `clusters`, such as an alias, a null or what the schema refuses, stops the change and the save. `remove` judges only the entries it leaves, so it takes out a faulty one, but still refuses an address it would have to print that is not one. So does a field at the top of the file that the schema does not know, at the save.
- **A fault nothing used only warns,** in one line on stderr before the write: in the vSwitch's `vlan`, `provider_id` or `subnets`, and for `add` in the other vSwitch files and the named cluster files. The line points at `autark8s check`, and names the fault itself where `check` does not list it.
- **Neither `vswitch cluster` command judges the address rules.** `cluster sync` does, and the OpenTofu module always does.

`status`, `sync` and `delete` judge the parts they use, and warn about the others: `status` uses the `provider_id`, `delete` also `clusters`, and `sync` also `vlan` and `subnets`, the `hosts` of the vSwitch's clusters, and the `region`, `address` and `provider_id` of those hosts. The refresh in `sync` repairs, so a field at the top of the file that the schema does not know does not stop it.

## How a host's commands read and write its file

The `host` and `hetzner host` commands take a host from the facade (`cli/internal/model/host.go`), except the plays (`install`, `configure`, `update`, `reboot`, `wipe`), which read the whole topology through the inventory, `host replace-drive` (which reads the host from the facade first, then the whole topology), and `host capacity`. The file is read once, and those bytes serve the checks, the warning line and the guard at the write.

- **Each command refuses a fault in the fields it uses,** in the words of the `topology-schema` check, and warns about the rest. `unlock` uses `address`. `prove mirror` and `replace-drive` use `address` and `storage`. `pull` uses `address` and `cpus`. `hetzner host` and `host add --hetzner` use `region`, `address` and `provider_id`.
- **A play refuses a fault anywhere under `topology/`,** `replace-drive`'s included.
- **A repeated `address` or `ip_last_octet` refuses a play only where the play uses it,** and elsewhere gives the warning line. The inventory holds every host, so refusing it anywhere would stop work on hosts that have no part in it.
  - An `address` is used when it is that of a host the play acts on. `configure` also writes the addresses of those hosts' API peers to them, so it uses those too.
  - An `ip_last_octet` is used when the play acts on a host of that cluster.
- **A fault in where the VMs are refuses a command only where the command uses it,** and elsewhere gives the warning line. The rules are in `topology`, so no command names a check or repeats a rule; checks that a command calls by name were rejected, as it would have to know which matter to it. A rule that needs an outside tool's answer would be a method of the facade too, with its code in a package below; no command uses such a rule yet. Each fault is given with the hosts and the clusters it stops ([the table](../docs/project/topology.md#rules-on-where-the-vms-are)). `Cluster.Resolve` refuses those of its cluster, and `Cluster.ResolveToEdit`, for a command that only edits, refuses none.
- **A command that reaches a host by its file's `address` refuses one that another host has,** before it connects or decrypts anything: `unlock`, `pull` and `prove mirror`. They compare the address of every other host file, whatever else is wrong in it, such as the `name` a copied file keeps. A fault in one gives the warning line, and a file whose address can't be read is not compared. `replace-drive` connects through the inventory, so the play's refusal covers it.
- **`passphrase` asks only that the host file exists.** It uses no fact from it.
- **Non-play host commands other than `host replace-drive` tolerate unknown top-level fields in existing host files** (with a warning line), because `topology.HostParts` checks only `name` and the fields a command uses; `pull` is the only one that edits an existing host file (`remove` deletes it, and `add` creates a new schema-checked file).
- **`pull` compares data.** A `hardware` block that states what the server has is left as it is, however it is laid out. It does not judge the block it replaces, but does judge the new one. A file without the block is refused: `pull` updates hardware and does not add it.
- **`remove` judges `hosts` and `node_pools` of every cluster,** also of one that does not list the host: a VM with a misspelt field could be on it. Of a destination it judges `hardware`, `storage`, `cpus` and `reserve_mib`, which say whether there is room. It reads all of this before OpenTofu runs for the first time, and checks before its first change that no file it would change was edited meanwhile.
- **`remove` refuses two files that are one through a link,** of all cluster files and the two it deletes, before OpenTofu runs. A change of the one would be a change of the other.
- **`remove` refuses to leave a cluster with no VM,** and so also with no host, before it changes a state or a file. The cluster schema refuses such a file, and there is no command that removes a cluster ([#932](https://github.com/a-h-i/autark8s/issues/932)). Its cost: a dead host with every VM of a cluster stays in the project until one of them can move.
- **A host's file is deleted last,** so that a removal cut short can be finished by the same command.

## How a cluster's commands read and write its files

`cluster signal`, `cluster issuer`, `cluster dns` (`add`, `remove`, `writer add`, `writer remove`), `cluster snapshot take`, `component add`, `patch add`, `upgrade`, `bootstrap`, `kubeconfig` and `talosconfig` take the cluster from the facade (`cli/internal/model/cluster.go`). It is the topology file with the cluster's folders under `kubernetes/` and `talos/`.

- **A fault in a field the command uses stops it,** in the words of the `topology-schema` check. A fault in another field gives the warning line.
- **A field at the top of the topology file that the schema does not know stops every command that saves,** `component add` included, since it could be any field, misspelt.
- **`cluster signal` reads the ingest from `autark8s.yaml`,** and refuses a field at its top that the schema does not know, as [the settings commands](#how-the-settings-are-changed) do. `signal add` and `remove`, `issuer add` and `remove`, and `cluster dns`, also refuse a fault in `certificates`, `dns`, `repo` and `trust`, which a cluster's derived files are made from.
- **Some use the whole topology file:** `add` and `remove` of `cluster signal`, `add`, `remove` and `default` of `cluster issuer`, which judge what `cluster sync` makes of it, `cluster dns`, `patch add`, and `observability retention set` and `unset` for a cluster. A misspelt `data_disks` would otherwise read as no data disk, and take the cluster's storage classes out.
- **What a cluster's derived files are made from** is taken with `Cluster.Resolve` by `cluster sync` and `cluster add`, and with `Cluster.ResolveToEdit`, which warns of VM faults instead of refusing them, by `add` and `remove` of `cluster signal`, `add`, `remove` and `default` of `cluster issuer`, `cluster dns`, and `observability set` and `unset`. Both give the cluster with its hosts, its address blocks and the settings, as they are to be with the changes that are not saved yet. `dns` and `entail` open none of these files themselves.
  - **All clusters a command takes share one read of each file for planning,** so `observability set` and `unset` plan every cluster from the same texts. Before a write, commands other than full `cluster sync` read the files again and refuse when one changed; full `cluster sync` writes over edits made while it runs ([the files of a sync](cluster-plans.md#the-files-of-a-sync)). They resolve every cluster before they ask a DNS driver.
  - **It judges the cluster's file, those of the hosts it lists and that of the vSwitch it is on against their schemas,** and by the rules no schema holds for the parts it uses, such as the vSwitch's VLAN and subnets. Of the other clusters it judges the `name`, `id` and `telemetry`, and of the other vSwitches the `clusters`. Any other fault there gives the warning line.
  - **It refuses a VM on a host the cluster does not list,** a listed host without a file, and an `id` another cluster has. The schemas can't see these: `autark8s check` finds them through `topology-schema` (which runs `topology.CheckAcross`) and `cluster-files` (which runs `cluster sync --check`).
  - **It takes a cluster with no host and no VM,** which the schema refuses, since that is how a cluster is taken down until there is a command for it ([#932](https://github.com/a-h-i/autark8s/issues/932)).
  - **A fault in a rule no schema holds gives a warning where it does not use the part,** such as a host's server number, or a subnet of another vSwitch.
- **Every text is made before the first write,** what `cluster sync` derives included, so a file that can't take its change leaves nothing behind. For commands other than full `cluster sync` (including `cluster sync --files-only`), the save also refuses when a file it read has changed since; full `cluster sync` writes over mid-run edits and checks only `c.Files.Conflicts()` (before upgrade, before DNS, and inside `Overwrite` before writing files). A write that the disk refuses can still stop halfway, and the command names what it wrote.
- **A linked file is written through its link,** and each file keeps its mode.
- **The topology file and the Flux entry are written anew** by `cli/internal/yamledit`, like the vSwitch file.

## The shell completes a project's names

On Tab, a command that takes a name of something in the project offers the names its files hold, and `cluster component add` the components too. The `hetzner vswitch`, `vswitch cluster`, `cluster signal` and `cluster issuer` commands offer only what fits them. A flag that takes such a name, or one of a fixed set of words, offers them for its value. In an activated shell, mise loads the completion itself; `autark8s completion <shell>` prints the script for anyone else.

- **A kind lists one sort of name** (`cli/autark8s/cmd/completion/`). These four read no file's content.
  - `completion.Cluster` is every `topology/clusters/<cluster>.yaml`, and each `cluster` command that takes an existing cluster offers it.
  - `completion.Host` is every `topology/hosts/<host>.yaml`, and each `host` and `hetzner host` command that takes an existing host offers it.
  - `completion.Component` is every component the CLI carries, each with its summary. `cluster component add` offers it after the cluster.
  - `completion.Root` is every folder under `tofu/` that has a `state.sops.yaml`, by its path from there, since `autark8s tofu` refuses any other. Folders that start with a dot are not searched: `tofu init` fills `.terraform/` with copies of modules. A linked folder is not searched either, although the command takes it: following links risks a cycle.
- **These read files, and no secret:**
  - `completion.Admin` is every admin in `autark8s.yaml`, for `admin remove`.
  - `completion.Switch`, `SyncableSwitch` and `DeletableSwitch` are the vSwitches that `status`, `sync` and `delete` take as far as the files tell: every one whose file is valid, those with a `provider_id` or a `vlan`, and those bound and with no cluster. `sync` and `delete` refuse by the same functions (`hetzner.CheckSyncable`, `hetzner.CheckDeletable`), so `delete` offers none when any vSwitch file can't be read.
  - `completion.AddToSwitch` offers the vSwitches `Switch` does, then the clusters on no vSwitch, and none when a vSwitch file can't be read. `completion.RemoveFromSwitch` offers the valid vSwitches that list a cluster, then the clusters on that one, also one without a topology file. Neither offers a cluster typed twice.
  - `completion.AddBlocks` and `RemoveBlocks` offer what `RemoveFromSwitch` does, the vSwitch and then a cluster on it. Then `RemoveBlocks` offers that cluster's blocks, none typed twice, and `AddBlocks` nothing.
  - `completion.AddSignals` and `RemoveSignals` offer the cluster, then the signals its file does not list, or lists, none typed twice.
- **A test finds those commands in the command tree** (`TestTabOffersTheNamesOfTheProject` in `cli/autark8s/main_test.go`): every runnable command under `cluster`, `host` and `hetzner host` unless the test names it as an exception with its reason.
- **A command says which kinds in one line,** `ValidArgsFunction: completion.Names(completion.Cluster)`, with one kind for each argument that takes a name, in order, or `completion.Repeated(completion.Host)` where it takes several of one, which offers no name twice. `cluster signal` and `vswitch cluster` `add` and `remove` set `completion.AddSignals`, `RemoveSignals`, `AddToSwitch` and `RemoveFromSwitch`, which are such functions themselves. A misspelled kind does not compile. No other code can read the kind back from the function.
- **A test presses Tab on every argument of every usage line** (`TestTabOnAnArgumentOffersNoFileNames` in `cli/autark8s/cmd/`), up to `--`, and fails when the shell would offer file names, unless the test names the argument as an exception with its reason: a new name, a path or free text. `admin add <name>` is a new name, although it also takes an admin who gets a second kind of key: offering the admins would suggest that the name has to exist. The test does not show that the names are of the right sort.
- **One filter keeps shell code out of Tab,** for every kind and every flag's names. A name is letters, digits, `-`, `_`, `.`, `@` and `/`, and each part between slashes starts with a letter, a digit or `_`: no flag, no `..` and no empty folder. A component's own summary passes beside it.
  - It does not check a name against the schemas. A cluster file named `Ci.yaml` is offered, and [the command refuses it](#names-of-clusters-hosts-and-vswitches).
  - **Rejected:** a filter for each kind, which keeps shell code out in several places. Also rejected: only the names the schemas allow, which leaves out an admin `Ada` without a word.
- **A flag says its completion in one line too,** with Cobra's `RegisterFlagCompletionFunc`, and it holds whatever arguments are typed:

  | Flag                                 | Offers                                                     |
  | ------------------------------------ | ---------------------------------------------------------- |
  | `vswitch add --cluster`              | the clusters                                               |
  | `cluster add --host`                 | the hosts                                                  |
  | `observability set --cluster`        | the clusters                                               |
  | `cluster patch add --pool`, `--node` | the node pools or the VMs of the cluster typed before it   |
  | `host remove --destroy`, `--move`    | the VMs on the host typed before it, and then another host |
  | `cluster patch add --role`           | the node roles                                             |
  | `cluster add --data`                 | the kinds of data                                          |
  | `cluster bootstrap --only`           | the phases                                                 |
  | `cluster talosconfig --role`         | the Talos roles                                            |
  | `check --only`, `--skip`             | the built-in checks, not those of a `--checks` folder      |
  - **VMs and node pools are read from the cluster files.** Before the cluster or host is typed, or when a file can't be read, nothing is offered.
  - **Fixed words come from the list the command checks against,** so the two can't differ. They are the CLI's own, so they are offered outside a project too.
  - **A repeated flag offers no value it already has** (`completion.Unused`), because `cluster add` and `vswitch add` refuse a name given twice. The flag itself is still offered. `host remove --move` and `--destroy` offer a VM again.
  - **Several values with commas,** such as `--role os:reader,os:operator`, are completed for the first only.

- **A test presses Tab on every flag that takes a value** (`TestTabOnAFlagsValueOffersNoFileNames` in `cli/autark8s/cmd/flag_completion_test.go`) and fails when the shell would offer file names, unless the test names the flag as an exception with its reason: a path, free text, or the five below. Numbers and yes-or-no flags are left out by their type.
- **Not completed (decided or external):**
  - `update --to`: only the network knows the releases.
  - `host prove mirror --degraded`: typed once after a drive fails, although the project's files know it.
  - `host replace-drive --old` and `host replace-drive --new`: a person names the drive, and the command never picks one ([why](mirrored-drives/replace-drive.md#a-person-names-the-drive)). The host file knows the id for `--old`; only the host knows the id for `--new`.
  - `cluster add --storage-pool`: it has a default, `vms`, although the project's files know it.

  Someone who misses `--degraded` or `--storage-pool` while replacing a drive would change this, `--degraded` first.

- **The command keeps its `Args`,** `Use`, question and refusal. Cobra gives the completion the arguments typed so far, without the flags, so a flag may stand anywhere among the names and nothing declares a count a second time.
- **Tab reads no linked file,** and no other that is not a regular one: reading a link to a pipe or a terminal would block the shell, and a repository can carry one. It offers nothing that would take reading it. What the commands read is unchanged.
- **Tab only reads the project's files.** It finds the project as the command does, `--project` or upwards, never from `AUTARK8S_PROJECT`. It runs no tool, asks and decrypts nothing, uses no network and makes no runtime folder.
- **Outside a project,** or when the names can't be listed, it offers nothing and prints no error. Where a command takes one name, the shell offers file names after it.
- **After `--`, no names are offered, in any command,** also one that would take a name there, such as `host passphrase -- <host>`. The shell offers file names, which `cluster tofu <cluster> -- plan -out ...` needs.
  - Cobra does not tell a completion that `--` was typed: `ArgsLenAtDash()` is the same with and without it. `main` hands the process's arguments to the completion, so only a test of the built command shows this.
  - A flag whose value is itself `--`, such as `--project --`, is not told apart.
- **The `hetzner host` commands offer every host,** also one that is not at Hetzner, which the command then refuses. "A host" means one thing in every command, and Tab opens no host file.
- **Every component is offered,** also one the cluster has, or cannot take and the command then refuses: leaving those out would have Tab open the cluster's files.
- **Only the vSwitches and signals that fit are offered,** unlike hosts and components. Offering every one would offer what the command then refuses or leaves alone. Its cost: Tab opens the vSwitch or cluster file, and a broken one offers nothing.
  - **Tab does not ask Robot.** A vSwitch that Robot has cancelled, renamed or lost is offered, and the command refuses it. One that only Robot knows is not offered to `status`.
  - **Tab looks at the list of signals only.** A signal is offered also where the command refuses the cluster, such as one whose own files list Alloy, and the command says why.
- **Rejected:** components without their summaries. A name such as `app:radar` says little.
- **A cluster is one that has a topology file,** for `cluster component add` as for every `cluster` command. It refuses a name without one, with or without a folder under `kubernetes/`, as `the project has no cluster <name>` with the file it looked for, and it refuses a topology file it cannot read. Both are refused before anything is written: taking any folder under `kubernetes/` wrote files into one that is no cluster, such as `settings`, and then failed.
- **Rejected:** a second kind for clusters that have a `kubernetes/` folder. "A cluster" would then have two meanings.
- **Rejected:** offering only the hosts in a `.hetzner` region.
- **Rejected:** offering names after `--` in the commands that pass nothing on. One rule is easier to know.
- **Not offered:** the IPv4 address that `hetzner host rescue` and `reset` also take. Only Robot knows the other servers, behind a secret and the network.
- **Rejected:** the kind in `cmd.Annotations`, or inferred from the command's name. Both are strings: a misspelled kind compiles and completes nothing.
- **Rejected:** one declaration that sets the usage, the count, the completion and the check together. It is more layer than the need, and for clusters a shared check would refuse nothing that reading the file does not refuse already.

### mise delivers it

`autark8s init` writes `.mise/conf.d/autark8s-completion.toml`, and `autark8s update` writes it whole each time, as it does the tools' file. It turns on mise's `experimental` setting and declares `autark8s completion {shell}` under `[completions]`. `mise.toml` wins over it.

- **mise registers it only when one of the project's active tools provides `autark8s`** ([tool_completions.rs](https://github.com/jdx/mise/blob/v2026.12.18/src/tool_completions.rs)). A release project pins it. A development project, made with `--checkout`, pins none, so nothing is completed there.
- **It follows the project:** Tab runs the version the project pins, and leaving the project removes the completion.
- **`min_version` refuses an older mise.** `[completions]` came in mise 2026.12.9, and later releases fixed it.
- **What `experimental` turns on by itself:** the completions of mise's registry, and registry names that resolve to experimental backends.
- **With shims nothing is loaded:** `mise completion <shell> --tool autark8s --install` does it once.
- **bash needs bash-completion.** Accepted: leaving bash out would leave those who have it with nothing.
- **Not tried:** macOS.
- **Rejected:** `.mise/conf.d/autark8s.toml` as the file's name. It shares its name with the tools' file, and reads as the place for any later setting.
- **Rejected:** an enter hook in the tools' file. It runs a script of ours in the adopter's shell, and leaving the project does not undo it.
- **Rejected:** mise's `packslip:` backend. It needs signed release manifests and another backend for the CLI in every project.
- **Rejected:** adding the file once and leaving it to the adopter. A later fix would have to merge with their edits.
- **Rejected:** a check of mise's version in `update`. The release note says to update mise first.

## How the platform reads topology and settings

Every subsystem reads the same source files under `topology/` and `autark8s.yaml`:

- **Schema validation:** the `topology-schema` check in `autark8s check` validates `topology/hosts/*.yaml`, `topology/clusters/*.yaml`, `topology/vswitches/*.yaml`, and `autark8s.yaml` against `cli/internal/check/home/share/schemas/{host,cluster,vswitch,project}.schema.json` (required keys, types, allowed values, no unknown keys). It also runs `topology.CheckOctets` (repeated `ip_last_octet` within a cluster), `topology.CheckVSwitchFile` (address rules A1 to A8 in a vSwitch file), `topology.CheckHostAddresses` (two hosts with one `address`), `topology.CheckAcross` (an `id` two clusters have, a listed host with no file, a VM on a host its cluster does not list, a cluster on two vSwitches, and a VLAN two vSwitches have), and `topology.CheckVMs` (rules on where the VMs are: exclusive core counts and overlap, missing storage pools, multi-host clusters on no vSwitch, repeated `libvirt_uri`, and exclusive VMs from two clusters on one host). A vSwitch that fails A1 to A8 is still compared by `CheckAcross`, though any vSwitch fault skips `CheckVMs`'s no-vSwitch check, and a broken host file still counts as present by filename.
- **OpenTofu:** each cluster root reads `hosts/`, `clusters/`, and `vswitches/` through [`tofu/modules/topology`](../tofu/modules/topology/README.md) (which enforces cross-file rules and derives networks and VM settings), then renders each VM's Talos machine config through [`tofu/modules/talos-config`](../tofu/modules/talos-config/README.md) with patches from `talos/<cluster>/patches/`.
- **Ansible:** before an `autark8s host` play (unless `ANSIBLE_INVENTORY` is set), the CLI validates `topology/`, the rules between its files, and the settings the hosts use (`admins`, `trust`, `dns`, `observability`), and writes a temporary inventory, deleted after the run. Each host gets its resolvers and the network settings of every cluster that lists it. Trust roots, admin keys, the ingest URL and the default resolvers come from `autark8s.yaml`. The project's `group_vars` and `host_vars` in `ansible/inventory/` are linked beside it (`cli/internal/ansible/`).
  - **The plays of one command read the project once** (`ansible.Hold`), and the real run gets the inventory of the dry run. Before it, the command compares every file it read, the names in the folders of `topology/`, and everything under `group_vars` and `host_vars`, and refuses when one is not what it was. It leaves out no name there: which file Ansible loads follows from its neighbours too, as an empty folder `all/` wins over `all.yml`.
  - **An edit while a play runs is not caught.** Ansible reads `group_vars` and `host_vars` from the project itself, after the comparison. **Rejected:** a private copy of both folders for the two runs, built only for an edit made in that time.
  - **`host replace-drive` compares before its first write only.** Filling a drive takes many plays over hours, and stopping between two of them for an edit would leave the drive half filled.
  - **Not compared:** `ansible.cfg`, the collections, and an inventory of the person's own.
  - **No arguments for Ansible:** the host commands refuse anything after `--`. An argument could override any variable past what the dry run showed, and would tie an adopter to the tool behind the command. A variable goes in the project's `host_vars` or `group_vars`, which are committed and compared; the way to a host, such as a jump host, in the operator's `~/.ssh/config`, as it differs per person and serves every command that uses `ssh`.
  - **`--trace` is Ansible's own log,** not the trace of `cluster sync`. That it holds no secret rests on `no_log` in the roles.
- **`autark8s cluster sync`:** derives files from `topology/`, `autark8s.yaml`, the cluster's DNS writer files, and `controllers/alloy/alloy-ingest.sops.yaml`. The `cluster-files` check fails if any derived file drifts from its inputs.
  - **Always:** `cluster-vars.yaml` and `lb-pools.yaml` under `kubernetes/<cluster>/`, `repo-vars.yaml`, `generated/observability-vars.yaml`, and `generated/kustomization.yaml` under `kubernetes/settings/` (with its `resources:` entry in `kubernetes/settings/kustomization.yaml`), `kubernetes/<cluster>/controllers/generated/kustomization.yaml`, and its `resources:` entry in `controllers/kustomization.yaml`.
  - **With data disks:** `storage-classes.yaml` and `topolvm-nodes-patch.yaml` under `controllers/generated/`.
  - **With an ingest (`observability.ingest`), non-empty `telemetry.signals`, and no hand-listed Alloy:** Alloy, its signals and its writer in `controllers/generated/kustomization.yaml`; a cluster that writes to another gets them only once `controllers/alloy/alloy-ingest.sops.yaml` exists, and sync then adds its entry to `controllers/kustomization.yaml` ([observability](observability/observability.md#what-decides-a-clusters-alloy)).
  - **With `selfsigned` or an active ACME issuer in `certificates.issuers` of `topology/clusters/<cluster>.yaml` (an ACME issuer is active once the cluster has a DNS writer file):** `configs/generated/clusterissuers.yaml` and `configs/generated/kustomization.yaml` (with `generated` listed in `configs/kustomization.yaml`). Predefined `selfsigned` renders without any DNS writer file or `adi-bridge`; when zero `ClusterIssuer`s render, `clusterissuers.yaml` is absent, and an empty `configs/generated/kustomization.yaml` (`resources: []`) is kept only while `configs/kustomization.yaml` already lists `generated`.
  - **With a DNS provider that has its writer file (`controllers/dns-<provider>.sops.yaml`):** `bridge.yaml` and `external-dns-<provider>/` under `controllers/generated/`, and the matching `resources:` entry in `controllers/kustomization.yaml`. When the cluster also opts into at least one ACME issuer: `adi-bridge-patch.yaml` and the `../../../autark8s/controllers/adi-bridge` entry in `controllers/generated/kustomization.yaml`; `configs/letsencrypt-dns01/provider/adi` in `configs/generated/kustomization.yaml`; `adi-bridge-tsig.sops.yaml` in both `controllers/` and `configs/`; and the matching `resources:` entries in `controllers/kustomization.yaml` and `configs/kustomization.yaml`.
  - **With a root in `trust.roots`:** `trust-roots.yaml` under `controllers/generated/`, and the trusted-roots callers' `components:` entries in `apps/kustomization.yaml` and `controllers/kustomization.yaml` (removed when none is named).
