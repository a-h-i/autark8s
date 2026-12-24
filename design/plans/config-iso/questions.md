# Questions for the maintainer

1. **What should a sync do for a VM that an earlier sync did not finish?** Iteration 1 already lets it be run again while the build folder and the config are the same. This is about the rest: the folder was wiped, or the config was changed, for one to correct what made the first sync fail.
   - **Repair it, in one plan (recommended):** iteration 2 as written. An adopter runs the sync again and nothing else. Each sync reads the state once more than today.
   - **Fail, and name the command:** an adopter runs one `cluster tofu -- apply` with a `-replace` for each such VM. It applies everything pending, without sync's list of deleted volumes and its refusal to delete DNS. A VM whose ISO was uploaded and whose start failed gives no error here: it installs the old config.
   - **Leave it:** no iteration 2. The same, and the command is only in the module's README, which an adopter has no reason to read.
2. **May iteration 1 be proven by one VM on `barn`?**
   - **Yes (recommended):** one control plane VM, set up as in the spike, installed twice, and removed after. Not timed; no server, no bootstrap and nothing shared. It costs an adopter nothing. This is an exception: `docs/contributing/live-proofs.md` names `tests/e2e/run cluster` for the modules. That stage never replaces a system disk, so as it is it would not show this fix.
   - **`tests/e2e/run cluster --keep`, then the same steps:** also shows the real `cluster sync`. The stage alone takes about 29 minutes and two servers.
3. **Should the ISO leave after the first boot?**
   - **No (recommended):** nothing restarts. A node reset with `talosctl reset` can still come back on an old config, and the ISO's secrets stay readable to root and `qemu` on the host, as the system disk's are. It goes to `design/not-doing.md` with [what would reopen it](decisions.md#the-iso-stays-after-the-first-boot).
   - **Yes, as a plan of its own:** every VM restarts once at the upgrade, each new VM once more after its install, and a wiped node does not come up until it is given an ISO.
