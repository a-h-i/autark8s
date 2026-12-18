# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The project's trusted roots: the files trust.roots lists, from the project's root, with only their
# CERTIFICATE blocks kept. A file that is missing, has no block, or has a block of another type is a problem.

locals {
  project_dir = dirname(local.project_file)
  root_paths  = try(distinct([for p in local.project.trust.roots : tostring(p)]), [])

  # Per file: its text with Windows line ends made plain, or null when it is missing, leaves the project, or is not text.
  root_texts = {
    for p in local.root_paths : p => (
      startswith(p, "/") || contains(split("/", p), "..") ? null : try(replace(file("${local.project_dir}/${p}"), "\r", ""), null)
    )
  }
  # Per file: the type of every BEGIN line, and every whole block with its body lines.
  root_types = { for p, t in local.root_texts : p => t == null ? [] : flatten(regexall("(?m)^-----BEGIN ([^-\n]+)-----$", t)) }
  root_blocks = {
    for p, t in local.root_texts : p => t == null ? [] : [
      for m in regexall("(?m)^-----BEGIN CERTIFICATE-----\n([A-Za-z0-9+/=\\s]+?)\n-----END CERTIFICATE-----$", t) :
      "-----BEGIN CERTIFICATE-----\n${join("\n", [for l in split("\n", m[0]) : trimspace(l) if trimspace(l) != ""])}\n-----END CERTIFICATE-----\n"
    ]
  }

  trust_roots = join("", flatten([for p in local.root_paths : local.root_blocks[p]]))

  trust_root_problems = concat(
    try(local.project.trust.roots, null) != null && length(local.root_paths) == 0 ? ["${local.project_file}: trust.roots must be a list of paths"] : [],
    flatten([
      for p in local.root_paths : (
        local.root_texts[p] == null ? ["${p} is not a text file inside the project"] :
        length(local.root_types[p]) == 0 ? ["${p} holds no PEM block"] :
        length([for t in local.root_types[p] : t if t != "CERTIFICATE"]) > 0 ? ["${p} holds a ${join(", ", distinct([for t in local.root_types[p] : t if t != "CERTIFICATE"]))} block, not only certificates"] :
        length(local.root_blocks[p]) != length(local.root_types[p]) ? ["${p} has a CERTIFICATE block that is not whole"] : []
      )
    ]),
  )
}
