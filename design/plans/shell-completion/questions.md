# Open questions

Both are for the maintainer. Neither holds up iteration 1.

1. **Which clusters does `cluster component add` take?** Today it takes any folder under `kubernetes/`. `cluster component add settings app:zot` writes seven files into `kubernetes/settings/apps/zot/`, then fails.
   - **Recommended:** the clusters of the topology, like every other command. One kind is then enough, and `settings` is refused before anything is written. It would also refuse a cluster that has a `kubernetes/` folder and no topology file, which it takes today, so the change needs its release note.
   - **Otherwise:** a second kind, for clusters that have a `kubernetes/` folder. Nothing is refused that is taken today, and there are two meanings of "a cluster" to explain.
   - **Needed by:** iteration 4.
2. **What comes second, delivery or host names?**
   - **Recommended:** delivery, when its spike has answered by the time iteration 1 merges. Until it ships, only those who load the script themselves see any of this. Otherwise host names go first.
   - **Needed by:** the end of iteration 1.
