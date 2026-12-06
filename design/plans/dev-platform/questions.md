# The dev platform: open questions

| #   | Question                                                                                                                                 | Who answers |
| --- | ---------------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| Q2  | What exactly may the root daemon do? Its requests need to be narrow verbs with limits it checks itself.                                  | Design      |
| Q5  | Who starts and stops the daemons, and in what language are the tools written?                                                            | Design      |
| Q6  | Do the pinned cert-manager and external-dns support RFC 2136 with TSIG and `caBundle` as assumed?                                        | To verify   |
| Q9  | Which pieces are in the first iteration? Proposed in design.md section 8.                                                                | Ahmed       |
| Q10 | How do the third-party services (DNS server, ACME CA, S3) run and get their addresses and privileged ports?                              | Design      |
| Q11 | Which resolver do the hosts and the clusters use, so that they resolve the `.internal` names too?                                        | Design      |
| Q12 | The OIDC stand-in: Keycloak, the fallback Ahmed named, or a ready-made mock OIDC server? The library route fails his test (findings.md). | Ahmed       |
