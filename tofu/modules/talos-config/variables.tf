# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

variable "cluster" {
  description = "The topology module's `cluster` output."
  type        = any
}

variable "vms" {
  description = "The topology module's `vms` output."
  type        = any
}

variable "secrets_bundle" {
  description = "The decrypted `talosctl gen secrets` YAML (talos/<cluster>/secrets.sops.yaml)."
  type        = string
  sensitive   = true
}

variable "installer_image" {
  description = "The Image Factory installer image, such as factory.talos.dev/metal-installer/<schematic>:v1.14.7."
  type        = string
}

variable "extra_patches_dir" {
  description = "Folder with the cluster's own patches: all/*.yaml, <role>/*.yaml, pools/<pool>/*.yaml and nodes/<vm>.yaml. A missing folder means no patches."
  type        = string
}

variable "trust_roots" {
  description = "PEM text of the CERTIFICATE blocks every node trusts besides its own roots: the topology module's `trust_roots` output. Empty renders no trusted roots document."
  type        = string
  default     = ""
  nullable    = false
}

variable "oidc" {
  description = "The OpenID Connect provider every API server trusts (talos/oidc.yaml, whose shape cli/internal/check/home/share/schemas/oidc.schema.json checks). Without issuer_url, no JWT authenticator is rendered."
  type = object({
    issuer_url      = optional(string, "")
    client_id       = optional(string, "")
    username_claim  = optional(string, "preferred_username")
    groups_claim    = optional(string, "roles")
    prefix          = optional(string, "oidc:")
    required_claims = optional(any, {})
  })
  default  = {}
  nullable = false

  # The two rules below guard the expressions the values are pasted into.
  validation {
    condition = alltrue([
      for k in concat([var.oidc.username_claim, var.oidc.groups_claim], try(keys(var.oidc.required_claims), ["not a map"])) :
      can(regex("^[A-Za-z_][A-Za-z0-9_]*$", k))
    ])
    error_message = "oidc: username_claim, groups_claim and every key of required_claims must be a claim name of letters, digits and underscores, not starting with a digit."
  }
  validation {
    condition = alltrue([
      for v in concat([var.oidc.prefix], try(values(var.oidc.required_claims), [])) :
      try(v == true || v == false, false) || can(regex("^[^'\\\\\\x00-\\x1f\\x7f]*$", v))
    ])
    error_message = "oidc: prefix and every value of required_claims must be text with no single quote, backslash or control character, or true or false."
  }
}
