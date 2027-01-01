// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// CheckSettings judges the named sections of the text of autark8s.yaml, and nothing else in it. A bad name under clusters
// passes: only a check of the whole file refuses it.
func CheckSettings(raw []byte, sections ...string) error {
	return checkSettings(raw, func(schema map[string]any) {
		narrow(schema, sections)
		if clusters, ok := schema["properties"].(map[string]any)["clusters"].(map[string]any); ok {
			anyName(clusters)
		}
	})
}

// anyName holds every entry of the schema of a map to the rule of its well named entries.
func anyName(schema map[string]any) {
	for _, entry := range schema["patternProperties"].(map[string]any) {
		schema["additionalProperties"] = entry
	}
	delete(schema, "properties")
}

// CheckOtherSettings judges every section of the text of autark8s.yaml that the schema knows, but for the named ones.
func CheckOtherSettings(raw []byte, sections ...string) error {
	return checkSettings(raw, func(schema map[string]any) {
		known := maps.Keys(schema["properties"].(map[string]any))
		narrow(schema, slices.DeleteFunc(slices.Collect(known), func(name string) bool { return slices.Contains(sections, name) }))
	})
}

// CheckKnownSettings refuses a top-level field of autark8s.yaml that its schema does not know.
func CheckKnownSettings(raw []byte) error { return checkSettings(raw, namesOnly) }

func checkSettings(raw []byte, change func(schema map[string]any)) error {
	var value any
	if file, err := yamledit.Parse(raw); err == nil && len(file.Docs()) == 1 && file.Docs()[0].Decode(&value) == nil && value == nil {
		return nil // A file with no setting is a project's that states none.
	}
	_, err := validate("autark8s.yaml", raw, compile("project", change))
	return err
}

// sayBadNames replaces the schema's lines for a bad name in the decoded autark8s.yaml with the rule and the way out.
func sayBadNames(value any, lines []string) []string {
	file, _ := value.(map[string]any)
	// refused adds the line for a name at place, and takes out the schema's lines that start with one of said.
	refused := func(err error, name, place, wayOut string, said ...string) {
		if err == nil {
			return
		}
		reason := err.Error()
		if name != "" {
			reason = strings.Replace(reason, strconv.Quote(name), strconv.Quote(field(name)), 1)
		}
		lines = slices.DeleteFunc(lines, func(line string) bool {
			return slices.ContainsFunc(said, func(start string) bool { return strings.HasPrefix(line, start) })
		})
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
			"  - at '/clusters': additional properties '"+field(name)+"' not allowed", "  - at '/clusters/"+field(name)+"': not allowed")
	}
	return lines
}
