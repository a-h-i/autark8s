# Plans that change a cluster

How `autark8s cluster sync` and `autark8s cluster upgrade` are built: what they read, a plan of steps, and the code that makes each change. What an upgrade does, and why, is in [kubernetes-upgrades.md](kubernetes-upgrades.md).

| Package                    | Holds                                                                                                                                |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `cli/internal/syncplan`    | The step and its messages, the part and the order among parts, the plan, its list, what runs it, and middleware. It knows no cluster |
| `cli/internal/clustersync` | The facts and what gathers them, the guards, a strategy for each kind of change, and those of the two commands                       |
| `cli/internal/declare`     | The strategies of the commands that declare, and the change of a topology file that they share                                       |
| `cli/internal/effects`     | The words for what the files that follow from the topology do in a cluster, and for what they leave to the operator                  |
| `cli/internal/synctrace`   | The trace of a sync, and the list of what may enter it                                                                               |
| `cli/autark8s/cmd/planrun` | Showing a plan, the question, the run, how it ended, and the closing lines, for any command with a plan                              |
| `cli/autark8s/cmd/cluster` | The flags, the run's private folder, the words of the question                                                                       |

A sync goes through them in this order:

1. **Gather:** the gatherers read the DNS, the Kubernetes CA, OpenTofu's plan and the nodes' versions, and the answers become [the facts](#the-facts).
2. **Refuse:** `Facts.Refusal` asks [the guards](#the-guards) about the facts as an upgrade leaves them.
3. **Build:** `Sync` composes the parts that [the strategies](#a-strategy) give for the facts, and `syncplan.New` makes one plan of them. Neither reads anything, so a test gives them values.
4. **List, preview, ask, run:** [`planrun.Run`](#the-run) does this with the plan, and the command exits by the results.

`--check` and `--files-only` have no plan of steps.

## What is read at once

| Reads                                                    | How                                                                              |
| -------------------------------------------------------- | -------------------------------------------------------------------------------- |
| The DNS and the Kubernetes CA                            | At once: neither needs the other, and neither writes. `sops` runs one at a time  |
| `tofu init`, then OpenTofu's plan                        | After both, in order: `init` can change the lock file, and the plan needs `init` |
| The versions of the nodes, each asked at once            | After the plan, which says which nodes it makes: those are not asked             |
| etcd's quorum where an upgrade is due, TopoLVM's volumes | After the versions, and the volumes only once no guard refuses                   |

- **A sync that can't read the DNS or the CA runs no OpenTofu,** so it leaves the lock file as it was.
- **One `sops` runs at a time,** by a lock in `cli/internal/secrets`: an age key can come from a command that asks for a passphrase, and two at one terminal would share the keystrokes.
- **The reads are a short, known list, on channels and goroutines of the standard library.**
  - **Rejected:** `errgroup`. It cancels the other reads at the first error, and a silent node is no failure.
  - **Rejected:** a circuit breaker. Sync asks each node once, so a time limit does its work. Reopen when sync becomes a controller that keeps running.
- **Each answer is kept with its own error, and looked at in a fixed order** once both are there: the DNS, then the CA. So what is printed, and which error is shown, doesn't depend on which read ends first.

## A strategy

A strategy is a function from the facts to a `syncplan.Part`, which is data. A part holds steps, or other parts and the order among them, never both, to any depth. `Sync` and `Upgrade` are the strategies of the two commands, and a command gives its own to `syncplan.New`.

- **The part that composes holds the order.** `After` has, for a part, an edge to each part that it waits for. A name can be a path further in, so a part can go between two parts of another:

  ```go
  After: map[string][]syncplan.Edge{
    "dns/cluster": {{Part: "kubernetes", Once: syncplan.HasEnded}},
    "vms":         {{Part: "kubernetes"}, {Part: "dns/cluster"}},
    "dns/deletes": {{Part: "vms"}},
  }
  ```

- **An edge has a condition.** `IsDone`, the default, holds what waits where the first is not done. `HasEnded` gives only the order: the first may also have failed or been held. After Ctrl-C nothing starts, whatever the condition.
  - **Along one way the loosest condition is left:** where C waits for B to have ended and B for A to be done, C waits for A to have ended. **Of two ways to one step the strictest counts.**
  - **Rejected:** a second list of parts that only come first, beside `After`. Whatever reads the order would then read two.
  - **Rejected:** the place in the list as the order. It breaks without a word once a part waits for one that is listed later.

- **A leaf knows nothing of its neighbours.** A step's `Needs` name steps of the same part only. So another strategy can use the leaf in another order.
  - **Rejected:** that each strategy names the steps it waits for. The order is then spread over the parts, and none can be used without its neighbours.
- **A part without a step keeps its place.** Each part has a beginning and an end in the graph. Where C waits for B and B for A, C waits for A when B has no step in this run, by the conditions of both edges.
- **In the plan, a step needs only the nearest steps it reaches that way,** and none that another of them waits for as strictly. Its ID is the path of its part with its own ID after it. The only step of a part needs no ID: it has the path alone, such as `dns`. `Results.Done` takes such a path too, and is true once every step at it or below it is done.
- **`syncplan.New` refuses** a circle, also one across levels or of parts without a step, a part with both steps and parts, a name that no part or step has, two parts of one name beside each other, and two steps of one ID. The error names the part that said it: `sync: "vms" waits for "dns/clster", which is no part of it`.
- **What a leaf can't know, `Sync` tells it:** whether changes follow the upgrade, which its words depend on, and the check of the files before the upgrade and the DNS.
- **Rejected:** choosing one strategy for a sync, and a fixed list of four or five plans. One sync can need DNS, files and an upgrade together, and a rollout over the nodes has dozens of steps.
- **A new kind of change takes** its strategy with its tests, its gatherer, its field in the facts with a line in the trace, what it makes its change with in `Changes`, and its part and order in `Sync`.

## A step

A step has an ID, the steps of its part that it needs, one command, and what comes before and after it.

**The change belongs to the step that runs it.** A strategy gives `syncplan.Step` a title and `Changes`. Each change names the action, the kind of object and its name. Fields give the old and new values. The zero value means absent. A known value can be empty, an unknown one is pending, and `output.Secret()` accepts no text. Each object whose data the project cannot restore has its own change marked `Loses`. Replacing a credentials file does not carry that mark. Git keeps the committed versions.

**One plan uses one form.** Sync still gives the title and `Lines` instead. `syncplan.New` refuses both forms on one step or different forms on runnable steps of one plan. A step that only carries messages counts as neither.

| Part      | When                            | For Kubernetes                                                                                                        |
| --------- | ------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `Title`   | in the list                     | the versions it goes from and to. `Lines` below it name the parts that have a line of their own                       |
| `Preview` | before the question             | `talosctl`'s dry run, then [the check](kubernetes-upgrades.md#the-check-of-etcd-and-the-nodes)                        |
| `Guard`   | just before the command         | in a sync, [that its files can still be written](#the-files-of-a-sync)                                                |
| `Run`     | after the yes                   | `talosctl upgrade-k8s`; where it stops, what this run finished, the check, and how to carry on                        |
| `Verify`  | after a command that ended well | [the check once more](kubernetes-upgrades.md#after-a-successful-upgrade), which fails on a kubelet on another version |

- **A preview that fails ends the command before the question.** A run with a list leaves it visible and says that no planned changes were applied.
- **A preview changes no version, and is not read-only:** `talosctl`'s dry run pulls the images and applies each control plane's machine config again.
- **Only a command that ended well can make a step done.** An upgrade that stopped at the manifests shows every kubelet on the new version, so a check alone can't tell. `Verify` can still fail the step, and is not asked after a failure.
- **The plan alone decides what runs next and how a step ended.** A step ends as `done`, `failed`, `held` or `not started`. It is held, and its command never starts, when a guard refuses or when a step it needs is not done. After Ctrl-C no command starts, and each step whose command was still to come is `not started`, whatever its guard answered.
- **After a step that failed, the run waits a moment for Ctrl-C.** It ends the tool at once and can reach autark8s a little later, and the next step would start in between.
- **Steps run one at a time, in the order given wherever their needs allow it.** Steps come in the order of their parts.
- **A plan is made in one place and can't be changed afterwards.** What was previewed is what runs.
- **Ctrl-C reads nothing more from the cluster.** Every read is under the run's context, so the list of what is done comes from what `talosctl` had shown.
- **Middleware is a decorator around each step.** `syncplan.New` takes it, and no command gives it any. Facts, guards and strategies are not decorated: behaviour in a wrapper is hidden from their tests.

## Messages

`cli/internal/output` gives a visitor the whole plan, a message, a question, a result, a table or the next instructions in order. The plan carries the subject and all the numbered steps, so the terminal can align the dependencies. The terminal view groups matching neighbours, keeps losses and individual setting keys separate, labels warnings and cleans each value with `printable`. A warning can go to either stream. The bridge for plans with `Lines` keeps their own wording and numbered list.

What the operator is told of a change belongs to the strategy that makes it, so every command that uses the strategy says the same. Such a command prints no message of its own about a change.

- **A message is a line, with those below it that belong to it,** such as the volumes below the warning that they go. It is a warning, where the operator has something to do, to check or to lose, or else information.
- **What is known before the question is in `Step.Messages`,** and is shown between the list and the question, in the order of the plan.
- **What comes out of the run is told as it comes.** The upgrade gets a `tell` function for it, which `planrun.Tell` gives: what its checks find, what it finished, and how to carry on.
- **A step with messages and nothing to run is no change.** It has no number, nothing waits for it, and it can't fail or be held. A plan with nothing else asks nothing. `syncplan.New` refuses a step that needs one, or one that needs a step.
- **A sync shows some messages before it has its plan:** what the files, the DNS, the snapshots, the lock file and the versions leave to the operator. What is read next is slow and can end the sync, so each is shown once it is known, as a plan of its own that changes nothing. These strategies are in `clustersync/notes.go`.
- **A title, a line and a message are one line each.** A control character in them, a line break included, is shown as `?`, so a name that was read from outside draws no false line.
- **Messages never enter [the trace](#the-trace).**
- **What a command does print itself:** what it waits for, what `--verbose` adds, the way on after an error before there is a plan, and its closing lines. `--check` and `--files-only` have no plan, and print the words of `effects` themselves.
- **Rejected:** warnings as a second kind of value beside the steps. Everything that handles a plan would then handle two.

## The run

`planrun.Run` prints and traces the list, previews the plan, shows the messages, asks, runs it, says [how each change ended](#the-end-of-a-run) where one is not done, and ends with the closing lines. What differs between commands is given to it:

- **The subject** heads the list. It need not be a cluster.
- **The question,** and what a no leaves.
- **The closing parts** say what was done and what to do next, from how the steps ended. They come after the run, well or not.
- **The input session** can carry answers buffered during earlier questions. `interact` decides when to ask and reads the answer. A failed write of the list stops the run before the preview. A failed write of the messages or question also stops the run, even with `--apply`. Once the steps run, their outcome stands even if a reader closes its pipe. A write failure on one stream leaves the other available.
- **A trace,** or none.

Both upgrade commands use `planrun.Run`. Each shows the snapshot in the list and names the saved file once it exists. If Kubernetes fails, the closing lines repeat the path from that run. The snapshot is separate from the count of project files.

### The end of a run

Where a plan has more than one change and one of them is not done, the run ends with how each did, by its number in the list:

```text
ci: 3 of 5 changes done

 1. done     etcd snapshot, saved encrypted in the current folder
 2. done     Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time
 3. FAILED   DNS: change api.ci.infra.example.com A to 203.0.113.6, 203.0.113.7, from 203.0.113.6
               main: the server refused the update
 4. done     Files: 2 written
 5. held     Machines, by 3

To go on: fix what failed, then run `autark8s cluster sync ci` again. It lists only what is left.
```

- **All of it goes to standard error, the reasons too,** so a script that keeps only that learns why. The line on the files goes to standard output.
- **While machines of the plan are not done, the files wait to be pushed:** "Commit the files, and push them once the machines are made". Flux would apply them before the nodes they need exist.
- **A reason is said once.** The run returns it as a `planrun.Shown`, which `main.go` does not print again. It still exits 1, or 130 after Ctrl-C.
- **A plan of one change ends with its reason as the command's error,** without a count and a list. Changes are counted, not the lines of the list.
- **`syncplan.Plan.Ended` draws it,** a pure function of the results and of what held each step. One function says what holds a step, for the run and for the end, so the end knows nothing of how the order is declared. A step that its own guard held has its reason instead.
- **The way on is in `clustersync.Closing`.** After an upgrade that failed it names `cluster upgrade`, then `cluster sync`.

## The plan of `cluster sync`

| Step         | It is there when                                                                                         | Its command                                                       |
| ------------ | -------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| `snapshot`   | Kubernetes will run                                                                                      | saves an encrypted etcd snapshot in the current folder            |
| `kubernetes` | [only the upgrade keeps the cluster from its file](kubernetes-upgrades.md#what-sync-does-with-a-version) | the upgrade of `cluster upgrade`, with sync's words on the way on |
| `dns`        | the DNS has a change                                                                                     | makes it at the providers                                         |
| `files`      | a file has a change                                                                                      | writes the files                                                  |
| `vms`        | OpenTofu's plan has a change                                                                             | applies the saved plan, with a certificate made just before       |

- **Kubernetes needs a saved snapshot.** Before the question both commands check the admins' age keys and try creating and removing an empty file in the current folder. After a yes, `etcdtake.Take` chooses a control plane and saves the snapshot as for `cluster snapshot take`. A failure holds Kubernetes and therefore Machines. The way on is the same command, which takes a new snapshot.
- **The DNS waits for the upgrade to have ended, and the files for the DNS,** done or not. So an upgrade comes first, and a failure stops neither.
  - **The files come after the DNS because of [its guard](#the-files-of-a-sync),** which refuses where a file to create is there already. Written first, the sync's own files would hold the DNS and the machines. The order can go once that guard no longer covers the files of another step.
- **The machines need the upgrade and the DNS.** A node made on the newer version can't join an older API server, and OpenTofu reaches the control planes through the API's name. They don't need the files, which Flux reads once they are pushed.
- **`cluster sync` and `cluster upgrade` share the snapshot and upgrade** and differ in what is around it.
- **A lost node or a missing or unverified etcd quorum leaves out `snapshot` and `kubernetes`.** Sync says why and goes on with changes the version policy allows. The `vms` step can start a stopped VM or make a missing one again.

## The list

A sync prints one numbered list of its steps in the order they run, before any Kubernetes dry run. The list has only the steps and their details:

```text
ci: 5 changes

 1. etcd snapshot, saved encrypted in the current folder
      create ci-<time>.snap.zst.age
 2. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time    after 1
 3. DNS: app zone shop.example.net made and delegated
 4. Files: 2 written
 5. Machines                                                               after 2, 3
      make worker-2 on host-4
      change the config of worker-1
      DELETE worker-1's data disk `fast` on host-1

What needs a step that fails is held, and the rest goes on.
```

- **Rejected:** an ASCII graph. With hosts, DNS, machines and the bootstrap in it, most joins no longer fit the drawing.
- **It is drawn from data by pure functions:** `syncplan.Plan.List` from the steps, `tofu.Plan.Lines` from OpenTofu's plan as JSON, and the titles and DNS lines in `clustersync` from `dns.Plan.Changes`. None reads what a tool prints for people.
- **`after` names only what holds the step,** and of that the nearest. A step that waits for another only to have ended has no `after` for it: the numbers give the order.
- **Files are counted.** `--verbose` names them. A failure to gather the DNS, Kubernetes CA or OpenTofu plan also names them, with `--files-only` as the way on. A version refusal names no files in the default output.
- **DNS:** what becomes of a zone is one line. Each record that is written or changed, and each that is deleted, has its own.
- **Machines:** a node is one line, whatever resources it is made of. `RESTART` marks a node that restarts, `START` a VM that is not running and would run again, whatever else changes on it, `BOOTSTRAP` a new etcd, `CUT OFF` a host whose VMs lose their way out until they restart, and `DELETE` what goes, the deletes last. An image on a host, such as a config ISO, holds no data, so it is made again or deleted in lower case.
- **A change without words is named by its address in OpenTofu,** a resource of the project's own included, so none is hidden. What only keeps an order between the VMs, and an output that is saved, is named where there is nothing else.
- **What can cost data follows the dry run, just above the question:** a period of telemetry that becomes shorter, TopoLVM or the trusted roots going away, each volume that is deleted or replaced, and a control plane whose etcd member is lost.
- **A tool's own output is held back and shown where the tool fails,** and so is a dry run that shows no step the command knows. OpenTofu's warnings are always shown, read from the log it writes as JSON: it prints them in the middle of the plan.
- **`--verbose` shows OpenTofu's whole plan before the list, and the dry run after it.** `--check` and `--files-only` take no `--verbose`.
- **Before a slow read,** a line on standard error says what sync waits for.

## The trace

`cluster sync --trace <file>` records the run, to find out later what happened or to send to someone who helps. In order, each with its time in UTC:

- the files that would change, the facts, the list, and the question with its answer. The [messages](#messages) are not in it;
- each step as it starts, and how it ended and why;
- the health of etcd and the nodes, at each check of an upgrade, and what an upgrade that stopped had finished on each node;
- each command as it starts, with its arguments, and its exit code and duration once it ends;
- the facts after an upgrade, marked as worked out and not read again.

How it is made:

- **The file is made before anything is read,** new and readable by its owner alone. A path where something is, also a link, is refused. Each line is written as it happens, so a sync that is killed leaves what it had. One that crashes says so, without the crash's own text. A write that fails doesn't stop the sync, which says at its end that the trace is not whole.
- **A process starts in two ways,** and the trace sees both through the `Watch` of `tool.Env`: a tool as a `tool.Cmd`, `mise env` included, and a DNS driver through `Env.Run`, which the ADI client is given to start it with (`client.ExecBy`). A new package that starts a process goes through one of them, or the trace misses it.
- **What may enter is a list,** in `cli/internal/synctrace/letin.go`; the rest is replaced by `(not shown)` or a note that something was left out. An environment, standard input and output have no way in at all.
  - **An argument** enters when it is a word that sync gives that tool, an address, a version, the name of a field sync reads, a path in the project, or a file sync makes in its private folder. An argument that is new in the code is not shown until it is on the list.
  - **An error** enters in the words of the CLI. The text of an error type of another library is left out, and so is the message of a DNS driver's error. `tool.Quoted` has two texts, one for the operator and one without what it quotes: an error that repeats what a tool printed, or a value of a decrypted file, has to be one.
  - **The health and what an upgrade finished** are read from what tools print. So a component enters by a list, a version and an address by their shape, and a node by the name in the cluster's file. Another node is not named.
  - **It can't tell a secret in plain words.** An error made with `fmt.Errorf` or `errors.New` enters whole, in the CLI and in a library alike. So do the list and the question. Such an error can hold a path outside the project, a DNS record's value, or a driver's name. So sync asks the operator to read the file before sending it.
- **It names hosts, addresses and domains,** and sync says so when it starts one.
- **`--check` and `--files-only` take no `--trace`,** and nothing reads a trace back.
- **Rejected:** taking known secrets out of what a tool said. A secret that a tool shortens, quotes or encodes would pass.

## The facts

`Facts` are what a sync read: which changes it has to make, what OpenTofu's plan does to the nodes, and the versions the nodes run.

- **They are never changed.** What a step does to them is a pure function that gives new ones, such as `upgraded`.
- **A run keeps them in order, in memory:** those its plan was made from, then those after the upgrade, which its step adds once it is done and hands to the trace.
- **They hold no secret.** The DNS plan holds the drivers with their credentials, so the facts only say whether it has a change, and the plan stays with its step.
- **A node that does not answer is a fact, and no failure.** Recovering a cluster runs through sync.

## The guards

A guard is a small pure function with one rule. It takes the facts, and lets a step go on or refuses it with the way on. `keepsDNS` takes what the plan deletes.

| Guard           | Refuses                                                                                                 |
| --------------- | ------------------------------------------------------------------------------------------------------- |
| `fileBehind`    | a file behind a node, when the plan makes and changes no node                                           |
| `minorByOrder`  | a plan that moves a running node to another minor, which only the upgrade does, node by node            |
| `versionPolicy` | a plan that makes nodes on versions that Kubernetes does not support together                           |
| `skippedMinor`  | a file two minors or more ahead. In `cluster upgrade`, `talosctl`'s dry run refuses it in its own words |
| `keepsDNS`      | an OpenTofu plan that deletes DNS. It is asked as soon as the plan is read, before the nodes are        |

- **The guards on versions judge the facts as an upgrade leaves them,** so none has to know whether one comes first. They are asked before the question, and again just before the `vms` step, on the newest facts. Nothing is read from the cluster again for that.
- **Where more than one refuses,** `fileBehind` is shown alone, then `minorByOrder` and `versionPolicy` together, and `skippedMinor` last.
- **With no node answering they refuse nothing.**
- **Rejected:** one guard on version skew that also knows whether an upgrade comes first. It was hard to follow and to test.

## The files of a sync

- **Nobody edits the project during a sync,** as with OpenTofu. Sync's help says so, and nothing guards against overwriting an edit. Sync writes what it showed, over an edit.
- **Two things are refused before the upgrade and before the DNS:** a file to create that is there by then, and two paths to change that are one file.
- **That holds for encrypted files too, as long as sync can read them.** Some are read again just before they are written: the ingest's list of users, so that two commands that add a user at once both keep their line, a file whose password is missing, and the TSIG file that a missing key is copied from.
- **Such a file that can't be read by then fails the step of the files,** after the upgrade and the DNS, and so does a TSIG file that is gone. No file is written then, the machines are changed all the same, and the next sync writes the files once that one is back.
- **Other commands refuse** a file that changed since they read it, `cluster sync --files-only` among them.
- **Rejected:** a check of every file before each step. Sync does not guard against a full disk of the workstation either.

## The plan of `cluster upgrade`

- **After verifying quorum it always plans the snapshot and Kubernetes, even when no upgrade looks due.** After a stop, every machine config can name the file's version while a kubelet or the manifests are behind, and this command is then the way on.
- **The command holds the private folder,** with the admin certificate of 12 hours, and removes it however the run ends.
- **The step prints as it goes,** since an upgrade takes long and the operator follows it. Where `talosctl`'s output goes, and who shows its messages, is given to it.

## A command that declares

A command that declares changes what the project states, including the topology, `autark8s.yaml`, tool pins and supplied credentials. A sync carries it out. `cluster signal add` and `remove`, and `cluster issuer add`, `remove` and `default`, are built so, and are what to copy. `cluster dns add` and `remove` and `cluster dns writer add` and `remove` are too, and also take credentials. `host add` is the smallest one: a new file, and the command that carries it out is `host install`.

| Part                                  | Does                                                                                                     |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| `model.Cluster`, such as `AddSignals` | Edits the file in memory, and says what the edit changed                                                 |
| `declare`, such as `Signals`          | The strategy gives the change, its messages and what it refuses                                          |
| `stated.part` in `declare`            | The one step: its preview refuses, and its run saves the files that are held in memory                   |
| `filechange`                          | The changes of the plan and the results after it, both from what a save gives: every file, by its path   |
| `declare.clusterTopology`             | The one step, in a part named after the cluster: it saves what the cluster holds, or has nothing to run  |
| `declare.projectFile`                 | The same for `autark8s.yaml`, in a part that comes before the cluster's in a plan that has both          |
| `cli/autark8s/cmd/planrun`            | Lists the plan, asks, and runs it, as for a sync. The command gives it the subject and the closing lines |

- **The preview groups each file with the settings it changes.** A list names only the members that join or leave. Each is an unnamed field of `output.List` with only `Is` or only `Was`, respectively. A setting names its parent and gives the key as a field. For a default issuer the field shows what the file states, while messages explain which issuer the cluster will use. A writer’s credentials appear only as a file, before the topology file when both change.
- **It shows the change of what is stated,** and leaves to the sync what the sync will do with it. One warning both give: `selfsigned` becomes the default issuer of the cluster that receives the telemetry, since senders that don't trust its certificate then deliver nothing. `entail.SelfSignsIngest` decides it and `effects.SelfSignedIngest` words it, for both and for `observability set`, which writes every cluster's files. The command compares the default before and after its edit, the sync `CLUSTER_ISSUER` in the cluster's files with the one it writes.
- **Its [messages](#messages) are about the statement itself,** such as that the project states no ingest. What is stated already is a step with a message and nothing to run.
- **It refuses from the project alone, in the step's preview,** after the list and before the question. No DNS driver, `sops` or `tofu` runs, but for a command that takes credentials: the provider's driver says which ones to ask for, and `sops` encrypts them in memory, both before the plan. A rule that the files plan has too is one function of `entail` that both call, such as `CheckAdditions` and `CheckIssuers`. A name that the file could not hold is refused as it is given, before the edit, and so is a removal that leaves several issuers without their default.
- **Saving checks again:** a file that changed since it was read is refused, and stays.
- **An error cleans what it quotes from a file** where it is made: only what a plan shows is cleaned for it.
- **A cluster declaration closes with the sync to run,** then the commit and the push.
- **`dns provider add` gathers its inputs before the plan.** It holds the original files while it [installs the driver in a copy](dns.md#5-what-the-cluster-runs), reports its capabilities, asks for values and seals credentials. `declare.Provider` describes the staged changes in one step. The preview checks both the staged files and the project settings. After confirmation the new file comes first, the lock precedes the pin, and the settings are checked again and saved last. A partial failure lists the writes and gives retry advice. Only success brings the reminder to delete readable credentials and the next commands, with writer repairs before cluster syncs.
- **No `--verbose` and no `--trace`** where the change is a line of one file.
- **A push before the sync leaves the cluster as it was.** This is the rule to check first for a new command. It holds where Flux reads only what a sync writes, as it does for the topology. Where the stated fact is itself a file that Flux applies, such as a Secret, the command needs an answer of its own for the time between the push and the sync. [The DNS commands](dns.md#5-what-the-cluster-runs) have theirs.
- **`autark8s check` finds a sync that was forgotten:** the files then don't follow from the topology.
