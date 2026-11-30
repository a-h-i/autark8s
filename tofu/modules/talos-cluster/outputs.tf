# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

output "cluster_id" {
  description = "The talos_cluster resource's ID."
  value       = talos_cluster.this.id
}
