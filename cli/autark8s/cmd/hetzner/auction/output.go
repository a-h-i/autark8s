// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"fmt"
	"io"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/hetzner/auction"
)

func values(v auction.Offer) string {
	if !v.Known {
		return "no PassMark scores yet"
	}
	return fmt.Sprintf("big memory %.0f%%, fast cores %.0f%%", v.Big*100, v.Fast*100)
}

func printReport(out io.Writer, r auction.Report) {
	for _, v := range r.Unknown {
		fmt.Fprintf(out, "NEW CPU %s, no PassMark scores (add them to [passmark] in the config): #%d %d GB, %s, %.2f EUR/month\n", auction.Display(v.CPU), v.ID, v.RAM, auction.Display(v.DC), v.Price)
	}
	for _, v := range r.Hits {
		fmt.Fprintf(out, "HIT #%d %s %d GB DDR%d, %s, %s: %.2f EUR/month, %s\n", v.ID, auction.Display(v.CPU), v.RAM, v.DDR, auction.Display(strings.Join(v.Disks, " + ")), auction.Display(v.DC), v.Price, values(v))
	}
	if !r.Once && !r.List {
		return
	}
	if r.Once {
		family := strings.Join(r.Families, " or ")
		if family == "" {
			family = "any CPU"
		}
		fmt.Fprintf(out, "%d scored listings in %s with %g GB or more; %s with %g GB or more up to %g EUR alerts at %.0f%% big memory. Best big memory value:\n", len(r.Scored), strings.Join(r.Datacenters, ", "), r.ListedRAM, family, r.AlertRAM, r.MaxPrice, r.Floor*100)
		r.Scored = r.Scored[:min(10, len(r.Scored))]
	}
	for _, v := range r.Scored {
		if r.List {
			fmt.Fprintf(out, "  #%d %s %d GB DDR%d, %s, %.2f EUR/month: %s\n", v.ID, auction.Display(v.CPU), v.RAM, v.DDR, auction.Display(v.DC), v.Price, values(v))
		} else {
			fmt.Fprintf(out, "  #%d %s %d GB DDR%d, %.2f EUR: %s\n", v.ID, auction.Display(v.CPU), v.RAM, v.DDR, v.Price, values(v))
		}
	}
}
