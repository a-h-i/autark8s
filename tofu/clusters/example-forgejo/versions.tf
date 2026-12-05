# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

terraform {
  required_version = ">= 1.11"

  # State in an S3-compatible bucket, encrypted by autark8s-tofu, which also
  # exports the bucket's credentials. No use_lockfile: not every S3-compatible
  # store supports the conditional writes the lock needs.
  backend "s3" {
    bucket                      = "example-tofu-state"
    key                         = "example-forgejo/terraform.tfstate"
    region                      = "region-1"
    endpoints                   = { s3 = "https://s3.region-1.example.com" }
    skip_region_validation      = true
    skip_credentials_validation = true
    skip_requesting_account_id  = true
    skip_metadata_api_check     = true
  }

  required_providers {
    talos = {
      source  = "siderolabs/talos"
      version = "0.12.0"
    }
    libvirt = {
      source  = "dmacvicar/libvirt"
      version = "0.9.9"
    }
    sops = {
      source  = "carlpett/sops"
      version = "1.4.1"
    }
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "5.15.0"
    }
  }
}
