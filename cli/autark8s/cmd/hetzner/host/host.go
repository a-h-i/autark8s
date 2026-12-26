// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package host holds the Hetzner host commands.
package host

import "github.com/spf13/cobra"

const probe = "\n\nRead `accounts/hetzner-robot.sops.yaml` with SOPS. No project files or Robot settings change. " +
	"SSH checks your workstation's known hosts. An unknown or changed key, including a new rescue key, gives `unreachable`. SSH does not add or update keys."

// Command returns the Hetzner host commands.
func Command() *cobra.Command {
	cmd := &cobra.Command{Use: "host", Short: "Inspect, name, rescue and reset dedicated servers"}
	cmd.AddCommand(listCommand(), statusCommand(), nameCommand(), rescueCommand(), resetCommand())
	return cmd
}
