# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

output "vm_ids" {
  description = "The domain UUIDs of the VMs on this host, keyed by VM name."
  value       = { for name, m in module.vm : name => m.domain_id }
}
