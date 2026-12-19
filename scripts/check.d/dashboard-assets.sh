# shellcheck shell=bash

# The init dashboards are generated from the platform's canonical dashboard tree.
check_dashboard_assets() {
  scripts/dashboard-assets --check
}
