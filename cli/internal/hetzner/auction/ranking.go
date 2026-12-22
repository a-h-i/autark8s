// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type marks struct{ cpu, single float64 }

type Offer struct {
	listing
	Known     bool
	Big, Fast float64
}

func cpuKey(cpu string) string { return strings.ToLower(strings.Join(strings.Fields(cpu), "")) }

func (c config) score(s listing) Offer {
	m, ok := c.marks[cpuKey(s.CPU)]
	v := Offer{listing: s, Known: ok}
	if !ok {
		return v
	}
	bonus := 1.0 / c.bonus
	if s.DDR == 5 {
		bonus = 1
	}
	v.Big = (m.cpu / c.baseMark) * (float64(s.RAM) / c.baseRAM) * (c.bigPrice / s.Price)
	v.Fast = (m.single / c.baseSingle) * bonus * (c.fastPrice / s.Price)
	return v
}

func (c config) wanted(cpu string) bool {
	name := strings.ToLower(cpu)
	return len(c.cpus) == 0 || slices.ContainsFunc(c.cpus, func(part string) bool { return strings.Contains(name, part) })
}

func (c config) hit(v Offer) bool {
	if !c.wanted(v.CPU) || float64(v.RAM) < c.alertRAM || v.Price > c.maxPrice {
		return false
	}
	if !v.Known {
		return len(c.cpus) > 0
	}
	return v.Big >= 1-c.threshold
}

type ranking struct{ scored, unknown []Offer }

func (c config) rank(rows []listing) (ranking, error) {
	var result ranking
	for _, s := range rows {
		if float64(s.RAM) < c.listedRAM || !slices.ContainsFunc(c.dcs, func(prefix string) bool { return strings.HasPrefix(s.DC, prefix) }) {
			continue
		}
		v := c.score(s)
		if !finite(v.Big*100) || !finite(v.Fast*100) {
			return ranking{}, fmt.Errorf("score overflow for #%d", s.ID)
		}
		if v.Known {
			result.scored = append(result.scored, v)
		} else if c.wanted(s.CPU) {
			result.unknown = append(result.unknown, v)
		}
	}
	slices.SortStableFunc(result.scored, func(a, b Offer) int { return cmp.Compare(b.Big, a.Big) })
	return result, nil
}
