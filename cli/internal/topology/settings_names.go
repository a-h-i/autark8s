// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// sayBadNames replaces the schema's lines for a bad name in the decoded autark8s.yaml with the rule and the way out.
func sayBadNames(value any, lines []string) []string {
	file, _ := value.(map[string]any)
	// refused adds the line for a name at place, and takes out the schema's line that starts with said.
	refused := func(err error, name, place, wayOut, said string) {
		if err == nil {
			return
		}
		reason := err.Error()
		if name != "" {
			reason = strings.Replace(reason, strconv.Quote(name), strconv.Quote(field(name)), 1)
		}
		lines = slices.DeleteFunc(lines, func(line string) bool { return strings.HasPrefix(line, said) })
		lines = append(lines, fmt.Sprintf("  - %s: %s%s", place, reason, wayOut))
	}
	observability, _ := file["observability"].(map[string]any)
	ingest, _ := observability["ingest"].(map[string]any)
	if name, ok := ingest["cluster"].(string); ok {
		err, wayOut := CheckIngestName(name), IngestWayOut
		if name == "" {
			err, wayOut = errors.New(EmptyIngestCluster), ""
		}
		refused(err, name, "observability.ingest.cluster", wayOut, "  - at '/observability/ingest/cluster': ")
	}
	clusters, _ := file["clusters"].(map[string]any)
	for name := range clusters {
		refused(CheckName(ClusterKind, name), name, "clusters."+field(name), "; if this is a stray key and no cluster runs under it, correct or remove it by hand",
			"  - at '/clusters': additional properties '"+field(name)+"' not allowed")
	}
	return lines
}
