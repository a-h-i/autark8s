# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The project's trusted roots: the files trust.roots lists, from the project's root, with only their CERTIFICATE
# blocks kept. Each file's problems follow the trust-roots check's rules, except that a symlink is followed:
# OpenTofu cannot resolve one, so only the check refuses a symlink that leaves the project.

locals {
  project_dir = dirname(local.project_file)
  root_paths  = try(distinct([for p in local.project.trust.roots : tostring(p)]), [])

  # Per file: whether its path leaves the project, and its text with Windows line ends made plain, or null.
  root_outside = { for p in local.root_paths : p => startswith(p, "/") || contains(split("/", p), "..") }
  root_texts = {
    for p in local.root_paths : p => local.root_outside[p] ? null : try(replace(file("${local.project_dir}/${p}"), "\r", ""), null)
  }

  # Per file: every line that holds a BEGIN, the type of every whole BEGIN line, the types other than CERTIFICATE,
  # and the body of every whole CERTIFICATE block with its whitespace taken out.
  root_begin_lines = { for p, t in local.root_texts : p => t == null ? [] : regexall("(?m)^.*-----BEGIN.*$", t) }
  root_types       = { for p, t in local.root_texts : p => t == null ? [] : flatten(regexall("(?m)^-----BEGIN ([^-\n]+)-----$", t)) }
  root_foreign     = { for p, types in local.root_types : p => distinct([for t in types : t if t != "CERTIFICATE"]) }
  root_bodies = {
    for p, t in local.root_texts : p => t == null ? [] : [
      for m in regexall("(?m)^-----BEGIN CERTIFICATE-----\n([A-Za-z0-9+/=\\s]+?)\n-----END CERTIFICATE-----$", t) : replace(m[0], "/\\s/", "")
    ]
  }
  root_bad_bodies = {
    for p, bodies in local.root_bodies : p => [
      for b in bodies : b if b == "" || !can(regex("^([A-Za-z0-9+/]{4})*([A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$", b))
    ]
  }

  trust_roots = join("", [
    for b in flatten([for p in local.root_paths : local.root_bodies[p]]) :
    "-----BEGIN CERTIFICATE-----\n${join("\n", regexall(".{1,64}", b))}\n-----END CERTIFICATE-----\n"
  ])

  trust_root_problems = concat(
    try(local.project.trust.roots, null) != null && length(local.root_paths) == 0 ? ["${local.project_file}: trust.roots must be a list of paths"] : [],
    flatten([
      for p in local.root_paths : (
        local.root_outside[p] ? ["${p} leaves the project: name it from the project's root, with no .. part"] :
        !try(fileexists("${local.project_dir}/${p}"), false) ? ["${p}: trust.roots names it, but there is no such file"] :
        local.root_texts[p] == null ? ["${p} is not a text file"] :
        length(local.root_begin_lines[p]) != length(local.root_types[p]) ? ["${p} has a BEGIN line that is not whole"] :
        length(local.root_types[p]) == 0 ? ["${p} holds no PEM block"] :
        length(local.root_foreign[p]) > 0 ? ["${p} holds a ${join(", ", local.root_foreign[p])} block, not only certificates"] :
        length(local.root_bodies[p]) != length(local.root_types[p]) ? ["${p} has a CERTIFICATE block that is not whole"] :
        length(local.root_bad_bodies[p]) > 0 ? ["${p} has a CERTIFICATE block that is not base64"] : []
      )
    ]),
  )
}
