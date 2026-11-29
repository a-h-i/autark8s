# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

output "machine_configs" {
  description = "Each VM's machine config, a multi-document YAML, keyed by VM name."
  sensitive   = true
  value       = { for name, c in data.talos_machine_configuration.this : name => c.machine_configuration }
}

output "machine_secrets" {
  description = "The cluster's secrets in the provider's machine_secrets shape."
  sensitive   = true
  value       = local.machine_secrets
}
