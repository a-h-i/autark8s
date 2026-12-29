// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/a-h-i/autark8s/dev-platform/internal/qemu"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

type description struct {
	CPU    string  `json:"cpu"`
	Memory float64 `json:"memory_gib"`
	Drives []struct {
		Type        protocol.DriveType `json:"type"`
		CapacityGiB float64            `json:"capacity_gib"`
	} `json:"drives"`
}

//go:embed offers/*.json
var offers embed.FS

var offerNames = []string{"single", "sata-pair", "nvme-pair"}

func offerChoices(context.Context, *protocol.EngineClient, string, []string) ([]choice, error) {
	var names []choice
	for _, name := range offerNames {
		names = append(names, choice{value: name})
	}
	return names, nil
}

func offerDescription(name string) (json.RawMessage, error) {
	if !slices.Contains(offerNames, name) {
		return nil, wrongUse("there is no offer %q: see autark8s-dev server offers", name)
	}
	return offers.ReadFile("offers/" + name + ".json")
}

func (l *commandLine) serverOffers(ctx context.Context, names []string) (reply, error) {
	if len(names) == 0 {
		names = offerNames
	}
	descriptions := make(map[string]json.RawMessage)
	for _, name := range names {
		raw, err := offerDescription(name)
		if err != nil {
			return nil, err
		}
		descriptions[name] = raw
	}
	return func(w io.Writer, asJSON bool) error {
		if asJSON {
			if len(names) == 1 {
				return printJSON(w, descriptions[names[0]])
			}
			return printJSON(w, descriptions)
		}
		types, probeErr := qemu.DriveTypes(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if probeErr != nil {
			fmt.Fprintln(l.stderr, "autark8s-dev:", explain(probeErr, "").Message)
		}
		table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
		fmt.Fprintln(table, "NAME\tMEMORY\tDRIVES\tDRIVES WORK HERE")
		for _, name := range names {
			var d description
			if err := json.Unmarshal(descriptions[name], &d); err != nil {
				return err
			}
			drive := d.Drives[0]
			kind, bus := "SATA SSD", "SATA"
			if drive.Type == protocol.DriveNVMe {
				kind, bus = "NVMe", "NVMe"
			}
			support := "yes"
			if probeErr != nil {
				support = "not known"
			} else if !slices.Contains(types, drive.Type) {
				support = "no, its QEMU has no " + bus
			}
			fmt.Fprintf(table, "%s\t%.0f GiB\t%d x %.0f GiB %s\t%s\n", name, d.Memory, len(d.Drives), drive.CapacityGiB, kind, support)
		}
		if err := table.Flush(); err != nil {
			return err
		}
		fmt.Fprintln(w, "Omit --offer for single. Use a pair for a mirror. IMAGE is a path or an HTTPS URL.")
		_, err := fmt.Fprintln(w, "autark8s-dev server create --offer NAME --image IMAGE")
		return err
	}, nil
}
