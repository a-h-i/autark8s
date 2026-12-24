# Questions for the maintainer

1. **May iteration 2 be proven by one VM on `barn`?**
   - **Yes (recommended):** one control plane VM, set up as in the spike, installed twice, and removed after. Not timed; no server, no bootstrap and nothing shared. It costs an adopter nothing.
   - **`tests/e2e/run cluster --keep`, then the same steps:** also shows the real `cluster sync`. The stage alone takes about 29 minutes and two servers.
2. **Should the ISO leave after the first boot?**
   - **No (recommended):** nothing restarts. A node reset with `talosctl reset` can still come back on an old config, and the ISO's secrets stay readable to root and `qemu` on the host, as the system disk's are. It goes to `design/not-doing.md` with [what would reopen it](decisions.md#the-iso-stays-after-the-first-boot).
   - **Yes, as a plan of its own:** every VM restarts once at the upgrade, each new VM once more after its install, and a wiped node does not come up until it is given an ISO.
