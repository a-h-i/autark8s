# A host with a replaced network card (#1245)

Status: approved 2027-01-01

The unlock and the repair of an encrypted host whose uplink's card was replaced, with no shell pasted into it.

## Scenarios

1. **The host comes back.** Given a configured, encrypted host whose uplink's card was replaced, and `rd.bootif=0` on its kernel's command line, when it is unlocked with `autark8s host unlock`, then the system boots and answers SSH at the host's address.
2. **The repair.** Given that host, when `autark8s host pull` and then `autark8s host configure --apply` have run, then the saved network profile, the kernels' command lines and the firewall name the new card, `rd.bootif=0` is gone, and the host runs on its own profile.
3. **It lasts.** Given the repaired host, when it reboots, then it unlocks over SSH and comes up as it did with the old card.
4. **A dry run tells.** Given the host of scenario 1, when `host configure` runs without a yes, then it says that the profile would get the new card's MAC, and changes nothing.
5. **It stops when the profile isn't clear.** Given no saved profile with the host's address, or more than one, when `host configure` runs, then it stops before it changes the network, and says which profiles it found and what to do.
6. **A failed switch goes back.** Given a host that can't be reached on its corrected profile, when `host configure` switches to it, then the host returns to the connection it had, and the run fails.
7. **Nothing else changes.** Given a host with its own card, when it boots or is configured, then it uses its saved profile as today, and a second run changes nothing.

## Proof

- Scenarios 1 to 4 and 7: `tests/host-vm/run`, on a configured VM that is started with another card.
- Scenarios 5 and 6: unit tests and the network role's own tests.

## Not covered

- Finding the new card without `rd.bootif=0`: that step stays with a person, at a console or in a rescue system.
- A host that wasn't configured with this release before its card died: the procedure by hand stays for it.
- A host whose root isn't encrypted, and real hardware.

## Findings (2027-01-01, in VMs, AlmaLinux 10.3)

| Host                                          | Card     | After the unlock                                       |
| --------------------------------------------- | -------- | ------------------------------------------------------ |
| as today                                      | new      | boots, and answers nothing                             |
| a boot unit that runs with `rd.bootif=0` only | new      | answers, on the initramfs's connection                 |
| `allowed-connections` taken out               | new      | answers                                                |
| `allowed-connections` taken out               | the same | uses the initramfs's connection, not the saved profile |

- The last row rules out taking the setting out: every normal boot would lose the saved profile's IPv6 and DNS servers.
- On the second host, `nmcli connection up` of the saved profile with the new MAC took 0.2 s, and the SSH session stayed open.
