# Inspect Hetzner hosts

One commit moves both queries and their callers together.

1. Exercise the approved scenarios through Cobra. Test redirects, malformed inventory and error redaction separately.
2. Register the commands in cli/autark8s/cmd/hetzner. In cli/internal/hetzner, read the project and decrypt the Robot account through SOPS. Send credentials only to the fixed Robot origin. Reject redirects and validate inventory before printing or probing.
3. Match list rows by address and status by recorded ID first. Probe Robot addresses with independent SSH connections and strict workstation key checks. An unrecognised rescue key means unreachable.
4. Retire the two script branches and migrate Bats coverage, the CLI references, troubleshooting and the breaking note. Compare offline fixtures and run affected checks before pushing.
