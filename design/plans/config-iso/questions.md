# Questions for the maintainer

1. **What should a stopped sync do when its ISO is no longer in the build folder?** This is only for the case that running it again can't repair: the folder was wiped, or the config changed since.
   - **Fail, and name the command that ends it (recommended):** iteration 2 as written. An adopter runs one command. Your "can simply be run again" then holds only while the folder and the config are the same.
   - **Repair itself:** sync plans a second time and shows both plans. An adopter runs nothing but the sync. It is the larger change, in the command everyone runs, for a rare case.
   - **Fail as today:** no iteration 2. The error names the VM's ISO and the missing file, and the command is only in the module's README, which an adopter has no reason to read.
2. **May iteration 1 be proven by one VM on `barn`?**
   - **Yes (recommended):** one control plane VM, set up as in the spike, installed twice, and removed after. Not timed; no server, no bootstrap and nothing shared. It costs an adopter nothing.
   - **`tests/e2e/run cluster --keep`, then the same steps:** also shows the real `cluster sync`. The stage alone takes about 29 minutes and two servers.
3. **Should the ISO leave after the first boot?**
   - **No (recommended):** nothing restarts. A node reset with `talosctl reset` can still come back on an old config, and the ISO's secrets stay readable to root and `qemu` on the host, as the system disk's are. It goes to `design/not-doing.md` with [what would reopen it](decisions.md#the-iso-stays-after-the-first-boot).
   - **Yes, as a plan of its own:** every VM restarts once at the upgrade, each new VM once more after its install, and a wiped node does not come up until it is given an ISO.
