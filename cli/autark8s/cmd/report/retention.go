// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package report

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// Retention says which periods become shorter, and where a stated one has no effect, one line each.
func Retention(r entail.Retention) []string {
	var lines []string
	for _, s := range r.Shorter {
		tenant := s.Tenant
		if tenant == "" {
			tenant = "every tenant without a period of its own"
		}
		lines = append(lines, fmt.Sprintf("%s of %s: from %s to %s", s.Signal, tenant, period(s.From), period(s.To)))
	}
	if len(r.Shorter) > 0 {
		lines = append(lines, fmt.Sprintf("data older than that is deleted for good once the change reaches %s", strings.Join(r.Stacks, " and ")))
	}
	for _, file := range r.Unread {
		lines = append(lines, fmt.Sprintf("%s can't be read, so a period in it that becomes shorter is not named here: compare it in git before you push", file))
	}
	if r.Unapplied {
		lines = append(lines, "no cluster of this project runs LGTM: the periods it states have no effect here")
	}
	for _, c := range r.Unreached {
		lines = append(lines, fmt.Sprintf("the periods this project states do not reach the LGTM of %s, which has no kustomization in %s/", c, entail.LGTMFolder(c)))
	}
	if !r.Unapplied {
		for _, c := range slices.Sorted(maps.Keys(r.Unsent)) {
			lines = append(lines, fmt.Sprintf("%s states a period for %s and does not send that: the period holds for what is stored", c, strings.Join(r.Unsent[c], " and ")))
		}
	}
	for _, file := range slices.Sorted(maps.Keys(r.Passed)) {
		lines = append(lines, fmt.Sprintf("%s changes Tempo's defaults, or its tenant `*`, which do not reach %s: a cluster with a period of its own for traces reads neither. Repeat them in your patch, under tempo.per_tenant_overrides.<cluster>", file, strings.Join(r.Passed[file], " and ")))
	}
	for i := range lines {
		lines[i] = "retention: " + lines[i]
	}
	return lines
}

// period is a period in days, or as Go writes it when it is no whole number of them.
func period(d time.Duration) string {
	const day = 24 * time.Hour
	switch {
	case d%day != 0:
		return d.String()
	case d == day:
		return "1 day"
	}
	return fmt.Sprintf("%d days", d/day)
}

// RetentionNotes says where the periods the project at root states have no effect; none when they can't be read, which the checks
// report.
func RetentionNotes(root string) []string {
	if _, err := project.ReadSettings(root); err != nil {
		return nil
	}
	notes, err := entail.RetentionNotes(root)
	if err != nil {
		return nil
	}
	return Retention(notes)
}
