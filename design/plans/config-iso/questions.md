# Questions for the maintainer

1. **May the proof have a second run, for the ssh pipe?** The run on `barn` that you decided uses `qemu:///system`, since `barn` runs no ssh server. It shows everything about the VM and nothing about the pipe, which every real host uses.
   - **Add `tests/e2e/run cluster` (recommended):** it makes a cluster on two AlmaLinux servers set up by our playbook, over ssh, with nothing new to write. It shows the first write to each new VM's volume, not a config change. It takes about 29 minutes. `docs/contributing/live-proofs.md` names it for the modules anyway.
   - **`barn` only:** the pipe then rests on the spike's run on `gobag`, a Fedora host, and on the stubbed test of the script.
2. **Should the host hold the whole ISO before it writes the volume?** The check you decided comes after the write. It finds a broken ISO, but the old one is gone by then.
   - **Yes (recommended):** the host puts the ISO in a temporary file, compares the hash, writes the volume and checks it as decided. A broken connection then leaves the old ISO whole, in both cuts that were run. It costs two lines, and the node's config is in a second file on the host, readable by root only, for as long as the write takes.
   - **No:** as the design has it now. A break costs something only when the node also installs before the next sync, and then it waits.
