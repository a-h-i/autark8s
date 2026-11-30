# Adding an admin

Gives one more person the right to decrypt every secret in the repo, and to log in to the servers.

- **Needs:** an existing admin, with their age key, and the new admin's age public key and SSH public key. [Setting up a workstation](../runbooks/set-up-a-workstation.md#4-your-age-key-admin-person) says how the new admin makes the age key. Neither public key is a secret.
- **Leaves:** every encrypted file readable by the new admin, and their SSH key on each server after its next Ansible run.

The existing admin does every step, from the repo root.

1. **Add the age public key** to `x-admins` in `.sops.yaml`, with an anchor of its own, in alphabetical order by person.
2. **Add the new anchor to every cluster's rule** under `creation_rules`. A YAML anchor can't append to a list, so each of those rules lists the admins one by one.
3. **Re-encrypt every file to the new list (person):**

   ```
   git ls-files -z '*.sops.yaml' ':!:.sops.yaml' | xargs -0 -n1 sops updatekeys -y
   ```

   - It covers only the files git tracks. Run `sops updatekeys -y <path>` on any untracked one.
   - Every file changes: only its list of recipients, not its values.
4. **Add the SSH public key** to `ansible/files/admins.pub`, one line per admin.
5. **Check and commit:**

   ```
   scripts/check --only sops-encrypted
   ```

   It prints `PASS sops-encrypted`. The new admin can then run `sops decrypt` on any file, once they have pulled the commit.
