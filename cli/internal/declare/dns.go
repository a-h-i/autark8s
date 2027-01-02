// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Writer states what the cluster writes its zones at the provider with, once change was made to it in memory: the credentials, whose
// file is encrypted, and the identity. saved gets what was written.
func Writer(c *model.Cluster, provider string, change model.WriterChange, saved func(model.Saved)) syncplan.Part {
	return clusterTopology(c, stated{
		title:    writerTitle(c.Name(), provider),
		lines:    writerLines(c.Name(), provider, change),
		messages: grantFirst(c.Name(), change),
	}, saved)
}

// newZone states the zone in autark8s.yaml, and its parent where the file lacks it. Where the file states the zone, the part is empty.
func newZone(settings *model.Settings, cluster string, zone model.ZoneChange, saved func(model.Saved)) syncplan.Part {
	if !zone.Added {
		return projectFile(settings, stated{}, saved)
	}
	name, is := printable.Text(zone.Name), zone.Zone
	s := stated{title: "DNS zone: " + name + ", in " + project.File}
	if zone.ParentAdded {
		s.lines = append(s.lines, fmt.Sprintf("dns.zones.%s: provider %s", is.Parent, is.Provider))
		s.messages = append(s.messages, syncplan.Message{Text: fmt.Sprintf("make sure %s exists at %s: the sync does not make it", is.Parent, is.Provider)})
	}
	line := fmt.Sprintf("dns.zones.%s: provider %s", name, is.Provider)
	if is.Parent == "" {
		s.messages = append(s.messages, syncplan.Message{Text: fmt.Sprintf("make sure %s exists at %s before %s is synced", name, is.Provider, cluster)})
	} else {
		line += ", parent " + is.Parent
	}
	s.lines = append(s.lines, line)
	return projectFile(settings, s, saved)
}

// ZoneWriter is what giving the cluster a zone does to its writer at the zone's provider.
type ZoneWriter struct {
	// Kept is the writer whose credentials stay, and Change what is new of it; each may be nil.
	Kept   *model.StatedWriter
	Change *model.WriterChange
	// Grants says that the provider's driver can grant an identity the zone.
	Grants bool
}

// Zone gives the cluster the zone, once that was done in memory: first the settings get a zone they lack. added is false where the
// cluster names it already, and sharing are the other clusters that do. saved gets what was written.
func Zone(c *model.Cluster, settings *model.Settings, zone model.ZoneChange, added bool, sharing []string, writer ZoneWriter, saved func(model.Saved)) syncplan.Part {
	name, provider := printable.Text(zone.Name), zone.Zone.Provider
	s := stated{title: "DNS zone: " + c.Name() + " writes " + name}
	if !zone.Added {
		said := name + " is in " + project.File + " already"
		if len(sharing) > 0 {
			said += "; shared with: " + strings.Join(sharing, ", ") + ", and each cluster keeps its own records, those of " + c.Name() + " with the owner ID " + entail.Owner(c.Name(), provider)
		}
		s.messages = append(s.messages, syncplan.Message{Text: said})
	}
	if added {
		s.lines = append(s.lines, fmt.Sprintf("dns.app_zones in %s: %s added", clusterFile(c.Name()), name))
	} else {
		s.title = writerTitle(c.Name(), provider)
		s.messages = append(s.messages, syncplan.Message{Text: c.Name() + " has " + name + " in dns.app_zones already"})
	}
	if writer.Kept != nil {
		s.messages = append(s.messages, keptWriter(c.Name(), provider, name, writer)...)
	}
	if writer.Change != nil {
		s.lines = append(s.lines, writerLines(c.Name(), provider, *writer.Change)...)
		s.messages = append(s.messages, grantFirst(c.Name(), *writer.Change)...)
	}
	file, own := newZone(settings, c.Name(), zone, saved), clusterTopology(c, s, saved)
	return syncplan.Part{Name: "zone", Parts: []syncplan.Part{file, own}, After: map[string][]syncplan.Edge{own.Name: {{Part: file.Name}}}}
}

// keptWriter says that the writer's file stays, and what the sync does with the zone and the identity.
func keptWriter(cluster, provider, zone string, writer ZoneWriter) []syncplan.Message {
	said := []syncplan.Message{{Text: cluster + " keeps the credentials in " + writer.Kept.File}}
	switch {
	case writer.Change != nil || !writer.Grants:
	case writer.Kept.Identity != "":
		said = append(said, syncplan.Message{Text: fmt.Sprintf("dns.writers.%s is %s: the sync grants it %s", provider, printable.Text(writer.Kept.Identity), zone)})
	default:
		said = append(said, syncplan.Message{Text: fmt.Sprintf("dns.writers.%s is not stated, so the sync grants %s to nobody: --writer <identity> states it, here or on `autark8s cluster dns writer add %s %s`", provider, zone, cluster, provider)})
	}
	return said
}

func writerTitle(cluster, provider string) string {
	return "DNS writer: what " + cluster + " writes its zones at " + provider + " with"
}

// grantFirst says to sync before the push, where the push alone would give the cluster credentials without a grant.
func grantFirst(cluster string, change model.WriterChange) []syncplan.Message {
	if !change.Credentials || !change.Was.Listed || change.Was.Identity == change.Is.Identity {
		return nil
	}
	return []syncplan.Message{{Text: "run the sync before you push: it grants " + printable.Text(change.Is.Identity) + " the zones, and the push gives " + cluster + " the new credentials"}}
}

// writerLines name what changes of the writer. The credentials are never in them.
func writerLines(cluster, provider string, change model.WriterChange) []string {
	var lines []string
	if change.Credentials {
		what := "new, encrypted"
		if change.Was.HasFile {
			what = "new credentials in place of those there, encrypted"
		}
		lines = append(lines, change.Is.File+": "+what)
	}
	if change.Was.Identity != change.Is.Identity {
		was := "none"
		if change.Was.Identity != "" {
			was = printable.Text(change.Was.Identity)
		}
		lines = append(lines, fmt.Sprintf("dns.writers.%s in %s: %s -> %s", provider, clusterFile(cluster), was, printable.Text(change.Is.Identity)))
	}
	return lines
}

// WriterNext says what to do once a change of the writer is stated. Flux applies new credentials in a file it applies already, so those
// alone need no sync, unless the identity or the driver they belong to waits for one: the project's files don't tell which was synced.
func WriterNext(cluster string, change model.WriterChange) syncplan.Message {
	if change.Was.Listed && change.Was.HasFile && change.Was.Identity == change.Is.Identity {
		return syncplan.Message{Text: "next: commit and push, and Flux gives " + cluster + " the new credentials. If the identity or the provider's driver changed since the last sync, run `autark8s cluster sync " + cluster + "` first"}
	}
	return Next(cluster)
}

// NoWriter takes out the writer that the cluster had at the provider, once that was done in memory. root is the project's, and saved
// gets what was written.
func NoWriter(c *model.Cluster, root, provider string, was model.StatedWriter, saved func(model.Saved)) (syncplan.Part, error) {
	s := stated{title: "DNS writer: " + c.Name() + " has none at " + provider + " any more"}
	if was.Nothing() {
		s.messages = []syncplan.Message{{Text: c.Name() + " has no writer for " + printable.Name(provider)}}
		return clusterTopology(c, s, saved), nil
	}
	grant := "any grant to its writer"
	if was.HasFile {
		s.lines = append(s.lines, was.File+": removed")
		keys, err := tsigKey(root, c.Name(), provider)
		if err != nil {
			return syncplan.Part{}, err
		}
		s.messages = append(s.messages, keys...)
	}
	if was.Identity != "" {
		s.lines = append(s.lines, identityGone(c.Name(), provider, was.Identity))
		grant = "the grants to " + printable.Text(was.Identity)
	}
	s.messages = append(s.messages, syncplan.Message{Warning: true,
		Text: fmt.Sprintf("stays at %s: the credentials and %s. autark8s deletes nothing at a provider: revoke them there", provider, grant)})
	return clusterTopology(c, s, saved), nil
}

// NoZone takes the zone from the cluster, once removal was made in memory. root is the project's, and saved gets what was written.
func NoZone(c *model.Cluster, root, zone string, removal model.AppZoneRemoval, saved func(model.Saved)) (syncplan.Part, error) {
	s := stated{title: "DNS zone: " + c.Name() + " no longer writes " + printable.Text(zone)}
	if !removal.Removed {
		s.messages = []syncplan.Message{{Text: c.Name() + " does not name " + printable.Name(zone) + " in dns.app_zones"}}
		return clusterTopology(c, s, saved), nil
	}
	provider := removal.Zone.Provider
	s.lines = []string{fmt.Sprintf("dns.app_zones in %s: %s removed", clusterFile(c.Name()), printable.Text(zone))}
	if removal.LastAtProvider && removal.Identity != "" {
		s.lines = append(s.lines, identityGone(c.Name(), provider, removal.Identity)+": "+c.Name()+" writes no other zone at "+provider)
	}
	if provider != "" {
		var err error
		if s.messages, err = zoneLeft(c.Name(), root, zone, removal); err != nil {
			return syncplan.Part{}, err
		}
	}
	return clusterTopology(c, s, saved), nil
}

// zoneLeft says what the removal of a zone leaves in the project and at the provider, and what takes the former out.
func zoneLeft(cluster, root, zone string, removal model.AppZoneRemoval) ([]syncplan.Message, error) {
	provider := removal.Zone.Provider
	said := []syncplan.Message{{Text: fmt.Sprintf("stays in the project: %s in %s: `autark8s dns zone remove %s` takes it out", zone, project.File, zone)}}
	if removal.LastAtProvider {
		file := project.DNSWriterPath(cluster, provider)
		there, err := exists(root, file)
		if err != nil {
			return nil, err
		}
		if there {
			said = append(said, syncplan.Message{Text: fmt.Sprintf("stays in the project: %s: `autark8s cluster dns writer remove %s %s` takes it out", file, cluster, provider)})
		}
		keys, err := tsigKey(root, cluster, provider)
		if err != nil {
			return nil, err
		}
		said = append(said, keys...)
	}
	left := []string{"the zone " + zone}
	if removal.Zone.Parent != "" {
		left = append(left, "its delegation from "+removal.Zone.Parent)
	}
	left = append(left, "the records marked "+entail.Owner(cluster, provider))
	if removal.Identity != "" {
		left = append(left, "the grant to "+printable.Text(removal.Identity))
	}
	return append(said, syncplan.Message{Warning: true,
		Text: fmt.Sprintf("stays at %s: %s. autark8s deletes nothing at a provider", provider, strings.Join(left, ", "))}), nil
}

// tsigKey says that the ADI bridge's TSIG files keep the provider's key, when the cluster has them.
func tsigKey(root, cluster, provider string) ([]syncplan.Message, error) {
	var files []string
	for _, folder := range []string{"controllers", "configs"} {
		file := path.Join("kubernetes", cluster, folder, entail.TSIGFile)
		there, err := exists(root, file)
		if err != nil {
			return nil, err
		}
		if there {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	return []syncplan.Message{{Text: fmt.Sprintf("stays in the project: a key for %s in %s, if they hold one", provider, strings.Join(files, " and "))}}, nil
}

func identityGone(cluster, provider, identity string) string {
	return fmt.Sprintf("dns.writers.%s in %s: %s removed", provider, clusterFile(cluster), printable.Text(identity))
}

func clusterFile(cluster string) string { return filepath.ToSlash(topology.ClusterFile("", cluster)) }

func exists(root, file string) (bool, error) {
	_, err := os.Stat(filepath.Join(root, file))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
