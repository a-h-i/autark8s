// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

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
	Cluster string
	// URL is the address as stated; empty for the cluster's own name.
	URL string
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
	return readIngest(root, ParseIngest)
}

// ReadReplacedIngest is ReadIngest for a command that states the ingest anew: the cluster's name it replaces is not judged.
func ReadReplacedIngest(root string) (Ingest, error) {
	return readIngest(root, parseReplacedIngest)
}

func readIngest(root string, parse func(*yaml.Node) (Ingest, error)) (Ingest, error) {
	section, err := readObservability(root)
	if err != nil {
		return Ingest{}, err
	}
	ingest, err := parse(section)
	if err != nil {
		return Ingest{}, fmt.Errorf("%s: %w", File, err)
	}
	return ingest, checkMoved(root, section, ingest)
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
	section, err := readObservability(root)
	if err != nil || section == nil {
		return nil, nil, err
	}
	var observability any
	if err := section.Decode(&observability); err != nil {
		return nil, nil, fmt.Errorf("%s: observability: %w", File, err)
	}
	if clusters, hosts, err = topology.ProjectRetention(observability); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", File, err)
	}
	return clusters, hosts, nil
}

func readObservability(root string) (*yaml.Node, error) {
	if _, err := ReadSettings(root); err != nil {
		return nil, err
	}
	docs, err := yamledit.Read(filepath.Join(root, File))
	if err != nil {
		return nil, err
	}
	if len(docs[0].Content) == 0 {
		return nil, nil
	}
	return yamledit.Get(docs[0].Content[0], "observability"), nil
}

// ParseIngest reads ingest of the observability section, nil for none. No malformed value is read as no ingest.
func ParseIngest(section *yaml.Node) (Ingest, error) {
	ingest, err := parseReplacedIngest(section)
	if err != nil {
		return ingest, err
	}
	if err := ingest.checkCluster(); err != nil {
		return ingest, fmt.Errorf("observability.ingest.cluster: %w%s", err, topology.IngestWayOut)
	}
	return ingest, nil
}

// parseReplacedIngest is ParseIngest that leaves the cluster's name unjudged.
func parseReplacedIngest(section *yaml.Node) (Ingest, error) {
	section = yamledit.Deref(section)
	if section == nil || section.Kind == 0 {
		return Ingest{}, nil
	}
	if section.Kind != yaml.MappingNode {
		return Ingest{}, errors.New("observability: must be a mapping")
	}
	if err := section.Decode(new(map[string]any)); err != nil {
		return Ingest{}, fmt.Errorf("observability: %w", err)
	}
	if yamledit.Key(section, "ingest") == nil {
		return Ingest{}, nil
	}
	const shape = "observability.ingest: must have cluster, url or both"
	node := yamledit.Deref(yamledit.Get(section, "ingest"))
	if node.Kind != yaml.MappingNode || len(node.Content) == 0 {
		return Ingest{}, errors.New(shape)
	}
	var ingest Ingest
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		field := map[string]*string{"cluster": &ingest.Cluster, "url": &ingest.URL}[key]
		if field == nil {
			return Ingest{}, fmt.Errorf("observability.ingest.%s: unknown setting; %s", key, shape)
		}
		value, ok := stringScalar(node.Content[i+1])
		if !ok || value == "" {
			if key == "cluster" {
				return Ingest{}, fmt.Errorf("observability.ingest.cluster: %s", topology.EmptyIngestCluster)
			}
			return Ingest{}, fmt.Errorf("observability.ingest.%s: must be a string that is not empty", key)
		}
		*field = value
	}
	return ingest, ingest.checkURL()
}

// checkMoved refuses a project that still has what observability.ingest replaces, naming each and the ways to move.
func checkMoved(root string, section *yaml.Node, ingest Ingest) error {
	var found []string
	if yamledit.Key(yamledit.Deref(section), "base_remote_url") != nil {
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

// SetIngest states the ingest in the project file, or takes the key out for the zero value, keeping the file's comments. It takes
// out base_remote_url, which the ingest replaces.
func SetIngest(root string, ingest Ingest) error {
	if err := ingest.Check(); err != nil {
		return err
	}
	return editProject(root, func(file *yaml.Node) error {
		if !ingest.Stated() {
			removeIngest(file, "base_remote_url", "ingest")
			return nil
		}
		section, err := yamledit.EnsureMap(file, "observability")
		if err != nil {
			return err
		}
		section.Style = 0
		node, err := yamledit.EnsureMap(section, "ingest")
		if err != nil {
			return err
		}
		for _, kv := range [][2]string{{"cluster", ingest.Cluster}, {"url", ingest.URL}} {
			if kv[1] == "" {
				removeKey(node, kv[0])
				continue
			}
			value := yamledit.Get(node, kv[0])
			if value == nil {
				value = &yaml.Node{}
				node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: kv[0]}, value)
			}
			value.SetString(kv[1])
		}
		if old := yamledit.Get(section, "base_remote_url"); old != nil && old.LineComment != "" {
			address := node.Content[len(node.Content)-1]
			address.LineComment = joinLines(address.LineComment, old.LineComment)
		}
		removeIngest(file, "base_remote_url")
		return nil
	})
}

// removeIngest takes the keys out of the observability section, and the section once it is empty.
func removeIngest(file *yaml.Node, keys ...string) {
	key, section := yamledit.Key(file, "observability"), yamledit.Get(file, "observability")
	var left string
	for _, k := range keys {
		left = joinLines(left, removeKey(section, k))
	}
	if section != nil && len(section.Content) == 0 {
		key.HeadComment = joinLines(key.HeadComment, left)
		removeKey(file, "observability")
	}
}

// removeKey takes key and its value out of the mapping m. A comment above the key stays, above what follows it; it is
// returned when nothing is left in m.
func removeKey(m *yaml.Node, key string) string {
	if m == nil {
		return ""
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		k, v := m.Content[i], m.Content[i+1]
		m.Content = append(m.Content[:i], m.Content[i+2:]...)
		comment := joinLines(k.HeadComment, k.FootComment, v.FootComment)
		switch {
		case comment == "":
		case i < len(m.Content):
			m.Content[i].HeadComment = joinLines(comment, m.Content[i].HeadComment)
		case i > 0:
			m.Content[i-2].FootComment = joinLines(m.Content[i-2].FootComment, comment)
		default:
			return comment
		}
		break
	}
	return ""
}

// joinLines joins the texts that are not empty, one per line.
func joinLines(texts ...string) string {
	var kept []string
	for _, t := range texts {
		if t != "" {
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, "\n")
}

// HostIngestAddress is the address the project's hosts send to: the ingest's, else base_remote_url of a project that has
// not moved. It is empty when the project states neither.
func HostIngestAddress(section *yaml.Node, zone string) (string, error) {
	ingest, err := ParseIngest(section)
	if err != nil {
		return "", fmt.Errorf("%s: %w", File, err)
	}
	old := yamledit.Get(yamledit.Deref(section), "base_remote_url")
	switch {
	case old != nil && ingest.Stated():
		return "", fmt.Errorf("%s has both observability.base_remote_url and observability.ingest: remove base_remote_url", File)
	case ingest.Stated():
		return ingest.Address(zone)
	case old != nil:
		url, ok := stringScalar(old)
		if !ok || !ingestURL.MatchString(url) {
			return "", fmt.Errorf("observability.base_remote_url in %s %s", File, ingestRule)
		}
		return url, nil
	}
	return "", nil
}
