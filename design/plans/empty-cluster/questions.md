# Open questions

For the maintainer. The design is written as if each recommendation were accepted.

## 1. Emptying `hosts` alone can't tear down the VMs. Is an order of two edits right?

OpenTofu reaches a host through a provider made from the file's `hosts`. With `hosts: []` it can't reach the VMs it should destroy ([finding](findings.md#opentofu)).

- **Recommended: `node_pools: {}` first, then `hosts: []`.** Sync tears down the VMs after the first edit, while the hosts are still listed. After the second it changes nothing. A sync of a file with both emptied, while the state still holds VMs, stops before it changes anything, with OpenTofu's `Provider instance not present`; the runbook has the order. It is the order an adopter already follows to take one host out.
- **The alternative: a provider for every host of the project,** whatever the cluster lists. One edit is then enough. It changes `providers.tf` in every adopter's cluster roots, and gives each cluster's plan providers for hosts it doesn't use. Whether an unreachable host would then fail every plan was not checked.
- **What would change the recommendation:** adopters who empty both at once in practice, and a trial that shows an unused provider never connects.

## 2. How does a control plane's system volume leave?

#932 says it carries `prevent_destroy` and that nobody removes that. It has carried none since v0.2.0.

- **Recommended: as any other volume leaves.** `cluster sync` lists each volume it deletes and asks. The person's yes to that list is the confirmation, and an agent never gives it for them. The runbook has the backup before that step. #932's line is corrected to say this.
- **The alternative: a second gate for a whole cluster,** such as typing its name. It costs a rule for one command, where `node_pools: {}` is already an edit nobody makes by accident. `--apply` asks nothing, today for a node and then for a cluster: the gate would be worth it if that is not acceptable.

## 3. A runbook, or a `cluster remove` command?

- **Recommended: the runbook, and no command yet.** Once the cluster is empty, what is left in the project is one `git rm`, one entry in `autark8s.yaml`, and commands that exist. Most of what is left is outside the project, where a command could only print a list.
- **The alternative: `cluster remove <cluster>`,** which accepts only an empty cluster whose state holds no VM, and removes its files, its `autark8s.yaml` entry and its place in a vSwitch file. It replaces two steps of the runbook, and costs a command with its tests, and a rule for each new part `cluster add` learns to write.
- **What would change the recommendation:** the real run of iteration 4 leaves a part behind or gets a step wrong, or adopters remove clusters often.
