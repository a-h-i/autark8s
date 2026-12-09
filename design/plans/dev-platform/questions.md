# The dev platform: open questions

| #   | Question                                                                                                                                  | Who answers |
| --- | ----------------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| Q2  | What exactly may the root daemon do? Its requests need to be narrow verbs with limits it checks itself.                                   | Design      |
| Q5  | Who starts and stops the daemons, and in what language are the tools written?                                                             | Design      |
| Q6  | Do the pinned cert-manager and external-dns support RFC 2136 with TSIG and `caBundle` as assumed?                                         | To verify   |
| Q9  | Which pieces are in the first iteration? Proposed in design.md section 8.                                                                 | Ahmed       |
| Q10 | How do the third-party services (DNS server, ACME CA, S3) run and get their addresses and privileged ports?                               | Design      |
| Q11 | Which resolver do the hosts and the clusters use, so that they resolve the `.internal` names too?                                         | Design      |
| Q12 | How does a stranger install the dev platform: the root daemon, the group, the systemd units and KVM, in one documented step?              | Design      |
| Q13 | Which workstations does it run on? Linux with KVM only, said up front, or more?                                                           | Ahmed       |
| Q14 | Beyond the provider-neutral flow, which rescue APIs get a convenience like `autark8s-robot`? Redfish would cover most servers with a BMC. | Ahmed       |
| Q15 | Stand-ins for a Git host and for a registry and its mirrors: a project needs both, and section 7 has neither.                             | Design      |
