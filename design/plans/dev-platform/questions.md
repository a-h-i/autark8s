# The dev platform: open questions

| #   | Question                                                                                                                                                                                       | Who answers |
| --- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| Q9  | Which pieces are in the first iteration? Proposed in design.md section 8.                                                                                                                      | Ahmed       |
| Q10 | Which software is each service (DNS server, ACME CA, S3), and which port does each take on the namespace's gateway address?                                                                    | Design      |
| Q11 | Which resolver do the servers and the clusters use, so that they resolve the `.internal` names too? A resolver needs port 53, which the user cannot bind.                                      | Design      |
| Q12 | How does a stranger install the dev platform: the root daemon, the group, the systemd units and KVM, in one documented step?                                                                   | Design      |
| Q13 | Which workstations does it run on? Linux with KVM only, said up front, or more?                                                                                                                | Ahmed       |
| Q14 | Which providers get a convenience like `autark8s-robot` on top of the provider-neutral flow? Redfish would cover most servers with a BMC. A question for autark8s, not for the dev platform.   | Ahmed       |
| Q15 | A stand-in for a registry and its mirrors: Flux takes the platform as an OCI artifact, and a platform under development is not published. Section 7 has none.                                  | Design      |
| Q16 | Which Git service: a bare repository served over SSH or HTTPS, or a ready-made host such as Forgejo? And how does the project's repository get there: a push, or a mirror of the working tree? | Design      |
| Q19 | How does a project hand its private CA's root to the API server on Talos, Grafana and kubelogin? One setting, or one per consumer?                                                             | Design      |
| Q22 | What are the CLI and the engine daemon called, and what do provider IDs look like? Names a person types.                                                                                       | Ahmed       |
| Q23 | Where do a server's base OS image and the rescue system come from, and which does a new server boot?                                                                                           | Design      |
| Q24 | Which SQLite driver: one in pure Go, or the C library through cgo?                                                                                                                             | Design      |
