# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The cluster's address blocks (rules A1 to A8) and their source-based routes. Lookups are in try() so bad input becomes a message.

locals {
  ipv4_pattern = "^((25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])\\.){3}(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])$"

  ipv4_subnet_list = [
    for s in try(local.vswitch.subnets, []) : s if can(regex(local.ipv4_pattern, s.ip))
  ]

  # The IPv4 subnets in file order; `index` sets the Talos routing table and rule priority.
  ipv4_subnets = [
    for i, s in local.ipv4_subnet_list : {
      index     = i
      ip        = s.ip
      mask      = s.mask
      gateway   = s.gateway
      cidr      = "${s.ip}/${s.mask}"
      network   = try(cidrhost("${s.ip}/${s.mask}", 0), "")
      broadcast = try(cidrhost("${s.ip}/${s.mask}", -1), "")
    }
  ]

  # Every block of every cluster in the file.
  all_blocks = flatten([
    for c, v in try(local.vswitch.clusters, {}) : [
      for a in try(v.addresses, []) : {
        cluster = c
        ip      = try(tostring(a.ip), "")
        prefix  = try(tostring(a.prefix), "")
        text    = "${try(a.ip, "")}/${try(a.prefix, "")}"
      }
    ]
  ])

  invalid_blocks = [
    for b in local.all_blocks : b
    if !(can(regex(local.ipv4_pattern, b.ip)) && can(cidrhost(b.text, 0)))
  ]

  # The blocks that are real IPv4 blocks, with their network address, size and subnets.
  blocks = [
    for b in local.all_blocks : merge(b, {
      net  = cidrhost(b.text, 0)
      cidr = "${cidrhost(b.text, 0)}/${b.prefix}"
      size = pow(2, 32 - tonumber(b.prefix))
      subnets = [
        for s in local.ipv4_subnets : s
        if try(cidrcontains(s.cidr, "${cidrhost(b.text, 0)}/${b.prefix}"), false)
      ]
    })
    if can(regex(local.ipv4_pattern, b.ip)) && can(cidrhost(b.text, 0))
  ]

  cluster_sizes = {
    for c in distinct([for b in local.blocks : b.cluster]) :
    c => sum([for b in local.blocks : b.size if b.cluster == c])
  }

  address_problems = concat(
    [for b in local.invalid_blocks : "${b.cluster}: ${b.text} is not a valid IPv4 block (A1)"],
    [for b in local.blocks : "${b.cluster}: ${b.text} is not aligned to its prefix (A2)" if b.net != b.ip],
    [for b in local.blocks : "${b.cluster}: ${b.text} is inside none of the vSwitch's IPv4 subnets (A3)" if length(b.subnets) == 0],
    flatten([
      for b in local.blocks : [
        for s in b.subnets : [
          for what, x in { network = s.network, gateway = s.gateway, broadcast = s.broadcast } :
          "${b.cluster}: ${b.text} holds the ${what} address ${x} of subnet ${s.cidr} (A4)"
          if try(cidrcontains(b.cidr, x), false)
        ]
      ]
    ]),
    flatten([
      for i, a in local.blocks : [
        for j, b in local.blocks :
        "${a.cluster}: ${a.text} overlaps ${b.cluster}: ${b.text} (A5)"
        if j > i && (try(cidrcontains(a.cidr, b.net), false) || try(cidrcontains(b.cidr, a.net), false))
      ]
    ]),
    [for c, n in local.cluster_sizes : "${c}: its blocks hold ${n} addresses, at most 31 (A6)" if n > 31],
    [
      for s in local.ipv4_subnets : "subnet ${s.cidr}: the mask must be 24 to 29 (A7)"
      if s.mask < 24 || s.mask > 29
    ],
    [
      for s in local.ipv4_subnets : "subnet ${s.cidr}: ${s.ip} is not the network address for its mask (A7)"
      if s.network != s.ip
    ],
    [
      for s in local.ipv4_subnets : "subnet ${s.cidr}: the gateway ${s.gateway} is outside it (A7)"
      if !try(cidrcontains(s.cidr, s.gateway), false)
    ],
    [
      for s in local.ipv4_subnets : "subnet ${s.cidr}: the gateway ${s.gateway} is the subnet's network or broadcast address (A7)"
      if s.gateway == s.network || s.gateway == s.broadcast
    ],
    length(local.ipv4_subnets) > 43 ? ["the vSwitch has ${length(local.ipv4_subnets)} IPv4 subnets, at most 43 (A8)"] : [],
  )

  # One entry per IPv4 subnet holding a block of this cluster: Talos table 210 + i, rule priority 2100 + i.
  public_routes = [
    for s in local.ipv4_subnets : {
      subnet   = "${s.network}/${s.mask}"
      gateway  = s.gateway
      table    = 210 + s.index
      priority = 2100 + s.index
    }
    if length([for b in local.blocks : b if b.cluster == var.cluster && contains([for x in b.subnets : x.index], s.index)]) > 0
  ]
}
