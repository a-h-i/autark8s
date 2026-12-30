// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

var ingestURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+)*$`)

const (
	ingestRule = "must be https://<host>[/<path>], with no port, query or trailing slash"

	// PlatformAlloy is the platform's Alloy as a cluster's own controllers/kustomization.yaml lists it.
	PlatformAlloy = "../../autark8s/controllers/alloy"
)

// Ingest is where the project's telemetry goes: observability.ingest of autark8s.yaml. The zero value is no ingest.
type Ingest struct {
	// Cluster is the project's cluster that is the ingest; empty when the ingest is outside the project.
	Cluster string `yaml:"cluster,omitempty"`
	// URL is the address as stated; empty for the cluster's own name.
	URL string `yaml:"url,omitempty"`
}

// Stated says the project has an ingest.
func (i Ingest) Stated() bool { return i != Ingest{} }

// Address is the base URL telemetry is sent to, or empty with no ingest. zone is dns.infra.zone.
func (i Ingest) Address(zone string) (string, error) {
	switch {
	case i.URL != "" || i.Cluster == "":
		return i.URL, nil
	case zone == "":
		return "", fmt.Errorf("set dns.infra.zone or observability.ingest.url in %s: the address of the ingest %s is https://%s.<dns.infra.zone>", File, i.Cluster, i.Cluster)
	}
	return "https://" + i.Cluster + "." + zone, nil
}

// Check refuses a cluster that can't be the ingest and a URL that is no ingest's.
func (i Ingest) Check() error {
	if err := i.checkCluster(); err != nil {
		return err
	}
	return i.checkURL()
}

func (i Ingest) checkCluster() error {
	if i.Cluster == "" {
		return nil
	}
	return topology.CheckIngestName(i.Cluster)
}

func (i Ingest) checkURL() error {
	if i.URL != "" && !ingestURL.MatchString(i.URL) {
		return fmt.Errorf("observability.ingest.url %s", ingestRule)
	}
	return nil
}

// ReadIngest reads the project's ingest. It refuses a value it does not understand, and a project that has not moved to
// observability.ingest.
func ReadIngest(root string) (Ingest, error) {
	settings, err := openSettings(root)
	if err != nil {
		return Ingest{}, err
	}
	return StatedIngest(root, settings)
}

// StatedIngest is ReadIngest for the settings, the value of the project file.
func StatedIngest(root string, settings *yamledit.Node) (Ingest, error) {
	ingest, err := ParseIngest(settings)
	if err != nil {
		return Ingest{}, fmt.Errorf("%s: %w", File, err)
	}
	return ingest, checkMoved(root, settings, ingest)
}

// ReplacedIngest is ReadIngest for a command that states the ingest anew: the cluster's name it replaces is not judged.
func ReplacedIngest(root string, settings *yamledit.Node) (Ingest, error) {
	ingest, err := parseReplacedIngest(settings)
	if err != nil {
		return Ingest{}, fmt.Errorf("%s: %w", File, err)
	}
	return ingest, checkMoved(root, settings, ingest)
}

// ReadIngestAddress is ReadIngest with the address telemetry is sent to.
func ReadIngestAddress(root string) (Ingest, string, error) {
	ingest, err := ReadIngest(root)
	if err != nil {
		return Ingest{}, "", err
	}
	d, err := ReadDNS(root)
	if err != nil {
		return Ingest{}, "", err
	}
	url, err := ingest.Address(d.Infra.Zone)
	return ingest, url, err
}

// ReadRetention reads how long the project states its telemetry is kept: observability.retention of autark8s.yaml, for its clusters
// and for its hosts. It refuses a value it does not understand.
func ReadRetention(root string) (clusters, hosts topology.Retention, err error) {
	settings, err := openSettings(root)
	if err != nil {
		return nil, nil, err
	}
	return ParseRetention(settings)
}

// ParseRetention is ReadRetention for the settings, the value of the project file.
func ParseRetention(settings *yamledit.Node) (clusters, hosts topology.Retention, err error) {
	section, _, err := observability(settings)
	if err == nil {
		clusters, hosts, err = topology.ProjectRetention(section)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", File, err)
	}
	return clusters, hosts, nil
}

// observability is the section of the settings, and whether they have one.
func observability(settings *yamledit.Node) (section any, stated bool, err error) {
	var file map[string]any
	err = settings.Decode(&file)
	section, stated = file["observability"]
	return section, stated, err
}

// oldAddress is observability.base_remote_url, which observability.ingest replaces, and whether the settings have it.
func oldAddress(settings *yamledit.Node) (value any, stated bool) {
	section, _, _ := observability(settings)
	fields, _ := section.(map[string]any)
	value, stated = fields["base_remote_url"]
	return value, stated
}

// ParseIngest reads observability.ingest of the settings. No malformed value is read as no ingest.
func ParseIngest(settings *yamledit.Node) (Ingest, error) {
	ingest, err := parseReplacedIngest(settings)
	if err != nil {
		return ingest, err
	}
	if err := ingest.checkCluster(); err != nil {
		return ingest, fmt.Errorf("observability.ingest.cluster: %w%s", err, topology.IngestWayOut)
	}
	return ingest, nil
}

// parseReplacedIngest is ParseIngest that leaves the cluster's name unjudged.
func parseReplacedIngest(settings *yamledit.Node) (Ingest, error) {
	section, stated, err := observability(settings)
	if err != nil || !stated {
		return Ingest{}, err
	}
	fields, ok := section.(map[string]any)
	if !ok {
		return Ingest{}, errors.New("observability: must be a mapping")
	}
	value, stated := fields["ingest"]
	if !stated {
		return Ingest{}, nil
	}
	const shape = "observability.ingest: must have cluster, url or both"
	settingsOf, ok := value.(map[string]any)
	if !ok || len(settingsOf) == 0 {
		return Ingest{}, errors.New(shape)
	}
	var ingest Ingest
	for _, key := range slices.Sorted(maps.Keys(settingsOf)) {
		field := map[string]*string{"cluster": &ingest.Cluster, "url": &ingest.URL}[key]
		if field == nil {
			return Ingest{}, fmt.Errorf("observability.ingest.%s: unknown setting; %s", key, shape)
		}
		text, _ := settingsOf[key].(string)
		if text == "" {
			if key == "cluster" {
				return Ingest{}, fmt.Errorf("observability.ingest.cluster: %s", topology.EmptyIngestCluster)
			}
			return Ingest{}, fmt.Errorf("observability.ingest.%s: must be a string that is not empty", key)
		}
		*field = text
	}
	return ingest, ingest.checkURL()
}

// checkMoved refuses a project that still has what observability.ingest replaces, naming each and the ways to move.
func checkMoved(root string, settings *yamledit.Node, ingest Ingest) error {
	var found []string
	if _, stated := oldAddress(settings); stated {
		found = append(found, File+" has observability.base_remote_url, which observability.ingest replaces")
	}
	if !ingest.Stated() {
		clusters, err := topology.EntryFiles(root)
		if err != nil {
			return err
		}
		for _, c := range clusters {
			own := OwnControllers(c.Cluster)
			listed, err := ListsAlloy(root, c.Cluster)
			if err != nil {
				return err
			}
			if listed {
				found = append(found, fmt.Sprintf("%s lists Alloy for the cluster %s, and %s states no observability.ingest", own, c.Cluster, File))
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	return fmt.Errorf("this project has not moved to observability.ingest:\n  %s\n"+
		"run `autark8s update`; it changes nothing on a project that is on this release already, which you move by hand:\n"+
		"  with an ingest: state observability.ingest in %s, as {cluster: <one of yours>}, {url: <its address>} or both, and remove base_remote_url;\n"+
		"    a cluster that lists Alloy goes on as it is, or follows the ingest once its Alloy entries are out and telemetry.signals of its topology file lists its signals\n"+
		"  with none: remove base_remote_url, and each cluster's entries of %s and alloy/alloy-ingest.sops.yaml from its controllers/kustomization.yaml;\n"+
		"    a host goes on sending until its next `autark8s host configure`, which stops its Alloy\n"+
		"  then run `autark8s cluster sync <cluster> --files-only` for each cluster",
		strings.Join(found, "\n  "), File, PlatformAlloy)
}

// OwnControllers is the kustomization of the cluster's controllers that its people edit, relative to the project's root.
func OwnControllers(cluster string) string {
	return path.Join("kubernetes", cluster, "controllers", "kustomization.yaml")
}

// ListsAlloy says whether the cluster's own controllers list the platform's Alloy or a component of it, themselves or through a
// folder of theirs.
func ListsAlloy(root, cluster string) (bool, error) {
	return kustomization.ReachesInto(filepath.Join(root, "kubernetes", cluster, "controllers"), "controllers/alloy", "generated")
}

// RunsLGTM says whether the cluster's apps list the platform's LGTM.
func RunsLGTM(root, cluster string) (bool, error) {
	return kustomization.Reaches(filepath.Join(root, "kubernetes", cluster, "apps"), "apps/lgtm")
}

// StateIn states the ingest in the settings, or takes the key out for the zero value, and the section once it is empty. It takes
// out base_remote_url, which the ingest replaces.
func (i Ingest) StateIn(settings *yamledit.Node) {
	settings.Get("observability", "base_remote_url").Remove()
	if i.Stated() {
		settings.Set(i, "observability", "ingest")
		return
	}
	settings.Get("observability", "ingest").Remove()
	section, stated, err := observability(settings)
	if fields, ok := section.(map[string]any); err == nil && stated && ok && len(fields) == 0 {
		settings.Get("observability").Remove()
	}
}

// HostIngestAddress is the address the project's hosts send to: the ingest's, else base_remote_url of a project that has
// not moved. It is empty when the project states neither.
func HostIngestAddress(settings *yamledit.Node, zone string) (string, error) {
	ingest, err := ParseIngest(settings)
	if err != nil {
		return "", fmt.Errorf("%s: %w", File, err)
	}
	old, hasOld := oldAddress(settings)
	switch {
	case hasOld && ingest.Stated():
		return "", fmt.Errorf("%s has both observability.base_remote_url and observability.ingest: remove base_remote_url", File)
	case ingest.Stated():
		return ingest.Address(zone)
	case hasOld:
		url, _ := old.(string)
		if !ingestURL.MatchString(url) {
			return "", fmt.Errorf("observability.base_remote_url in %s %s", File, ingestRule)
		}
		return url, nil
	}
	return "", nil
}
