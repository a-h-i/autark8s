// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/common/model"
	"gopkg.in/yaml.v3"
)

// HostsTenant is the tenant of the hosts together.
const HostsTenant = "hosts"

// Retention is how long signals are kept, by signal, each period as a person wrote it.
type Retention map[string]string

const (
	shortestPeriod = 24 * time.Hour
	periodRule     = "a period is a Prometheus duration of 24h or more, such as 30d, 48h or 1y"
)

// Period reads a period, and refuses one that no store can keep.
func Period(text string) (time.Duration, error) {
	d, err := model.ParseDuration(text)
	if err != nil || time.Duration(d) < shortestPeriod {
		return 0, fmt.Errorf("%q is none; %s", text, periodRule)
	}
	return time.Duration(d), nil
}

// Retention is telemetry.retention of the cluster's topology file, empty without it. It refuses a value it does not understand.
func (c Cluster) Retention() (Retention, error) {
	if c.telemetry == nil {
		return nil, nil
	}
	var telemetry any
	if err := c.telemetry.Decode(&telemetry); err != nil {
		return nil, fmt.Errorf("%s: telemetry: %w", c.path, err)
	}
	r, err := clusterRetention(c.Name, telemetry)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.path, err)
	}
	return r, nil
}

// clusterRetention reads retention of a cluster's telemetry section.
func clusterRetention(cluster string, telemetry any) (Retention, error) {
	section, ok := telemetry.(map[string]any)
	if !ok {
		return nil, errors.New("telemetry must be a mapping")
	}
	value, stated := section["retention"]
	if !stated {
		return nil, nil
	}
	if cluster == HostsTenant {
		return nil, fmt.Errorf("telemetry.retention: a cluster named %s can't state a period, which would be the hosts': state theirs as observability.retention.hosts in autark8s.yaml, or give the cluster another name", HostsTenant)
	}
	return parseRetention("telemetry.retention", value, signals)
}

// ProjectRetention reads retention of the observability section of autark8s.yaml, nil for none: the periods of the clusters and
// those of the hosts, which have no traces.
func ProjectRetention(observability any) (clusters, hosts Retention, err error) {
	const key = "observability.retention"
	if observability == nil {
		return nil, nil, nil
	}
	section, ok := observability.(map[string]any)
	if !ok {
		return nil, nil, errors.New("observability: must be a mapping")
	}
	value, stated := section["retention"]
	if !stated {
		return nil, nil, nil
	}
	whom, ok := value.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%s: must be a mapping of clusters, hosts or both", key)
	}
	for _, name := range slices.Sorted(maps.Keys(whom)) {
		switch name {
		case "clusters":
			clusters, err = parseRetention(key+".clusters", whom[name], signals)
		case HostsTenant:
			withoutTraces := slices.DeleteFunc(slices.Clone(signals), func(s string) bool { return s == "traces" })
			hosts, err = parseRetention(key+".hosts", whom[name], withoutTraces)
		default:
			err = fmt.Errorf("%s.%s: unknown setting; state clusters or hosts, or a cluster's own periods as telemetry.retention in its topology file", key, name)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return clusters, hosts, nil
}

// parseRetention reads a period for each of the signals that value, found at key, states.
func parseRetention(key string, value any, signals []string) (Retention, error) {
	stated, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: must be a mapping of signals to periods, as {logs: 30d}", key)
	}
	r := Retention{}
	for _, signal := range slices.Sorted(maps.Keys(stated)) {
		if !slices.Contains(signals, signal) {
			return nil, fmt.Errorf("%s.%s: no signal that is kept here; those are %s", key, signal, strings.Join(signals, ", "))
		}
		text, ok := stated[signal].(string)
		if !ok {
			text = fmt.Sprint(stated[signal])
		}
		if _, err := Period(text); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", key, signal, err)
		}
		r[signal] = text
	}
	return r, nil
}

// checkRetention refuses a period the schemas let through, in the content of the project file or a cluster's topology file.
func checkRetention(path string, doc map[string]any) error {
	var err error
	if path == "autark8s.yaml" {
		_, _, err = ProjectRetention(doc["observability"])
	} else if telemetry, stated := doc["telemetry"]; stated {
		name, _ := doc["name"].(string)
		_, err = clusterRetention(name, telemetry)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// AddRetention returns raw, the content of a cluster's topology file, with the periods added to telemetry.retention. Every other
// line is as it was. It refuses a layout it can't edit that way, and a signal with a period already.
func AddRetention(raw []byte, periods Retention) ([]byte, error) {
	out := raw
	want := Retention{}
	for _, signal := range signals {
		period, stated := periods[signal]
		if !stated {
			continue
		}
		want[signal] = period
		next, err := withPeriod(out, signal, period)
		if err != nil || !onlyTelemetryDiffers(raw, next, "retention") {
			return nil, errRetentionLayout
		}
		out = next
	}
	var file struct {
		Telemetry struct{ Retention Retention }
	}
	if err := yaml.Unmarshal(out, &file); err != nil {
		return nil, errRetentionLayout
	}
	for signal, period := range want {
		if file.Telemetry.Retention[signal] != period {
			return nil, errRetentionLayout
		}
	}
	return out, nil
}

var errRetentionLayout = errors.New("can't add to telemetry.retention in the way the file is laid out")

func withPeriod(raw []byte, signal, period string) ([]byte, error) {
	t, err := readTelemetryText(raw)
	if err != nil {
		return nil, err
	}
	switch retention := t.value("retention"); {
	case t.telemetry == nil:
		return t.withTelemetry("retention: { " + signal + ": " + period + " }"), nil
	case retention == nil:
		return t.withEntry(t.telemetry, "retention: { "+signal+": "+period+" }")
	default:
		return t.withEntry(retention, signal+": "+period)
	}
}
