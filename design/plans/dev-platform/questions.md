# The dev platform: open questions

| #   | Question                                                                                                                                                                                       | Who answers |
| --- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| Q2  | What exactly may the root daemon do? Its requests need to be narrow verbs with limits it checks itself.                                                                                        | Design      |
| Q5  | Who starts and stops the daemons, and in what language are the tools written?                                                                                                                  | Design      |
| Q9  | Which pieces are in the first iteration? Proposed in design.md section 8.                                                                                                                      | Ahmed       |
| Q10 | How do the third-party services (DNS server, ACME CA, S3) run and get their addresses and privileged ports?                                                                                    | Design      |
| Q11 | Which resolver do the hosts and the clusters use, so that they resolve the `.internal` names too?                                                                                              | Design      |
| Q12 | How does a stranger install the dev platform: the root daemon, the group, the systemd units and KVM, in one documented step?                                                                   | Design      |
| Q13 | Which workstations does it run on? Linux with KVM only, said up front, or more?                                                                                                                | Ahmed       |
| Q14 | Which providers get a convenience like `autark8s-robot` on top of the provider-neutral flow? Redfish would cover most servers with a BMC. A question for autark8s, not for the dev platform.   | Ahmed       |
| Q15 | A stand-in for a registry and its mirrors: Flux takes the platform as an OCI artifact, and a platform under development is not published. Section 7 has none.                                  | Design      |
| Q16 | Which Git service: a bare repository served over SSH or HTTPS, or a ready-made host such as Forgejo? And how does the project's repository get there: a push, or a mirror of the working tree? | Design      |
| Q17 | Is a Robot stand-in dropped for good, or a later adapter on top of the engine's verbs, so that `autark8s-robot` runs end to end somewhere?                                                     | Ahmed       |
| Q18 | What is the issuer called when the CA is not Let's Encrypt? The apps' Certificates name `letsencrypt-dns01`. A name an adopter's files carry.                                                  | Ahmed       |
| Q19 | How does a project hand its private CA's root to the API server on Talos, Grafana and kubelogin? One setting, or one per consumer?                                                             | Design      |
| Q20 | How do the network's firewall rules survive a firewalld reload and a Docker restart? A permanent zone at install, or the daemon putting them back?                                             | Design      |
| Q21 | Which workstation firewalls does the root daemon handle: firewalld only, or also `ufw` and none? Part of Q13.                                                                                  | Ahmed       |
