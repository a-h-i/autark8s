// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s creates and maintains autark8s projects.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = "dev"

func main() {
	if err := root().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "autark8s:", err)
		os.Exit(1)
	}
}

func root() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "autark8s",
		Short:         "Create and maintain autark8s projects",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.PersistentFlags().String("project", ".", "a folder inside the project to work on")
	cmd.AddCommand(initCommand(), addCommand())
	return cmd
}

func initCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init [directory]",
		Short: "Make a folder an autark8s project",
		Long:  "Writes " + project.File + " into the folder, which marks it as a project's root. The folder is created if it does not exist; nothing in it is overwritten.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if err := project.Init(dir); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "created %s in %s\n", project.File, dir)
			return nil
		},
	}
}

func addCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a part to the project",
	}
	cmd.AddCommand(addHostCommand())
	return cmd
}

func addHostCommand() *cobra.Command {
	var host project.Host
	cmd := &cobra.Command{
		Use:   "host <name>",
		Short: "Add a host's starter file to the topology",
		Long:  "Writes topology/hosts/<name>.yaml with every CPU shared and no storage. Edit it to say which CPUs are exclusive and how the drives are used.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			start, err := cmd.Flags().GetString("project")
			if err != nil {
				return err
			}
			root, err := project.Root(start)
			if err != nil {
				return err
			}
			host.Name = args[0]
			path, err := project.AddHost(root, host)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "created %s\n", path)
			return nil
		},
	}
	cmd.Flags().StringVar(&host.Address, "address", "", "the host's public IPv4 address")
	cmd.Flags().StringVar(&host.Region, "region", "", "where the host is, such as fsn1.hetzner")
	cmd.Flags().IntVar(&host.CPUs, "cpus", 0, "how many CPUs the host has, counting threads")
	cmd.Flags().IntVar(&host.MemoryMiB, "memory-mib", 0, "the host's memory in MiB")
	for _, flag := range []string{"address", "region", "cpus", "memory-mib"} {
		_ = cmd.MarkFlagRequired(flag)
	}
	return cmd
}
