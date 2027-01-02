// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"errors"
	"fmt"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// RepairLinks gives every link of the daemon's plain DNS, as a new link has, and answers those it set.
func (l *Linux) RepairLinks(ctx context.Context) ([]string, error) {
	links, err := l.Links(ctx)
	if err != nil {
		return nil, err
	}
	var repaired []string
	var failures []error
	for _, link := range links {
		if _, marked := protocol.ParseLinkAlias(link.Alias); !marked {
			continue
		}
		if err := l.setEach(ctx, plainDNS(link.Name)); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", link.Name, err))
			continue
		}
		repaired = append(repaired, link.Name)
	}
	return repaired, errors.Join(failures...)
}
