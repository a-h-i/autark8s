# Generated secrets

**Why:** adopters make and copy passwords by hand, and nothing replaces one that leaked.

**What changes:** the CLI makes an app's passwords, which [`secret new --generate`](../../secrets.md#4-adding-or-changing-a-secret) does, and an app's Postgres password can be replaced without the app failing.

**Steps, each useful alone:**

2. **Postgres rotation with a grace period, as a command.** A Postgres user has one password: open connections survive a change, and new ones with the old password fail at once. So two users with the same rights take turns: the app moves to the second, its pods restart, and only then does the first get a new password. A short trial comes first: whether CloudNativePG 1.31 can carry it, whether tables made by one user stay usable by the other, and PgBouncer. A schedule may follow, once the command has proved itself.
3. **OpenBao that is easy to start.** No outside KMS, and a restore that has been run on a cluster. Only when someone needs a log of who read what, or a separate database user per app or person.

**Not doing:** a KMS server of our own, OpenBao's own namespaces feature, and rotation for apps that can't load a new password.

**How we'll know:** the next app added to one of the maintainer's projects gets its passwords without anyone making one.
