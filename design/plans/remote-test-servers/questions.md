# Real hardware for the tests: open questions

| #   | Question                                                                                                                                                                             | Who answers |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------- |
| Q1  | Where does the lab's project live: a private repository, a folder outside this repo, or somewhere else? How are its secrets, DNS zone and state bucket kept apart from an adopter's? | Ahmed       |
| Q2  | Which overlay: a host-level WireGuard + VXLAN/Geneve mesh, Talos KubeSpan, a mix, or something else? Does it get a design of its own?                                                | Design      |
| Q3  | How does public ingress work without a provider subnet: a Gateway on the hosts' addresses, a floating address, BGP, or something else?                                               | Design      |
| Q4  | When do the second and third boxes arrive: with the first working overlay, or with the first release rehearsal?                                                                      | Ahmed       |
| Q5  | Who runs a release rehearsal, how often, and which release is the baseline?                                                                                                          | Ahmed       |
| Q6  | Does the lab also prove bare-metal Talos ([#135](https://github.com/a-h-i/autark8s/issues/135)), or only the host-and-VM shape?                                                      | Ahmed       |
| Q7  | How is the lab reached and kept safe: SSH keys only, a bastion, a firewall, a VPN?                                                                                                   | Design      |
