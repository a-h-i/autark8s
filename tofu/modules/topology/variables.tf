# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

variable "topology_dir" {
  description = "Path to the topology/ folder, holding hosts/*.yaml and clusters/*.yaml."
  type        = string
}

variable "cluster" {
  description = "Name of the cluster: reads <topology_dir>/clusters/<cluster>.yaml."
  type        = string
}

variable "project_file" {
  description = "Path to the project's autark8s.yaml. Null means the file beside topology_dir; a file that does not exist means the built-in defaults."
  type        = string
  default     = null
}
