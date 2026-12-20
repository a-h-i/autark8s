locals {
  api = "api"
}

data "azurerm_dns_zone" "parent" {
  name = "infra.example.com"
}

provider "azurerm" {
  features {}
}

provider "azurerm" {
  alias = "dns"
  features {}
}

resource "azurerm_dns_zone" "ci" {
  name = "ci.infra.example.com"
}

resource "azurerm_dns_ns_record" "ci" {
  name = "ci"
}

resource "azurerm_dns_a_record" "api" {
  name = "api"
}

resource "azurerm_dns_zone" "app" {
  name = "dev.example.com"
}

resource "azurerm_dns_ns_record" "app" {
  name = "dev"
}

resource "azurerm_role_assignment" "ci" {
  scope = azurerm_dns_zone.ci.id
}

resource "azurerm_role_assignment" "app" {
  scope = azurerm_dns_zone.app.id
}

moved {
  from = module.cluster.azurerm_dns_zone.ci
  to   = azurerm_dns_zone.ci
}
moved {
  from = module.cluster.azurerm_dns_ns_record.ci
  to   = azurerm_dns_ns_record.ci
}
moved {
  from = module.cluster.azurerm_dns_a_record.api
  to   = azurerm_dns_a_record.api
}
moved {
  from = module.cluster.azurerm_dns_zone.app
  to   = azurerm_dns_zone.app
}
moved {
  from = module.cluster.azurerm_dns_ns_record.app
  to   = azurerm_dns_ns_record.app
}
moved {
  from = module.cluster.azurerm_role_assignment.ci
  to   = azurerm_role_assignment.ci
}
moved {
  from = module.cluster.azurerm_role_assignment.app
  to   = azurerm_role_assignment.app
}
