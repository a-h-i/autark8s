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
	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// Writer states what the cluster writes its zones at the provider with, once change was made to it in memory: the credentials, whose
// file is encrypted, and the identity. saved gets what was written.
func Writer(c *model.Cluster, root, provider string, change model.WriterChange, saved func(model.Saved)) syncplan.Part {
	return clusterTopology(c, stated{
		title:    "DNS writer at " + provider,
		changes:  withSetting(dnsFiles(c, root, provider), "dns.writers", provider, change.Was.Identity, change.Is.Identity),
		messages: grantFirst(c.Name(), change),
	}, saved)
}

// newZone states the zone in autark8s.yaml, and its parent where the file lacks it. Where the file states the zone, the part is empty.
func newZone(settings *model.Settings, cluster string, zone model.ZoneChange, saved func(model.Saved)) syncplan.Part {
	if !zone.Added {
		return projectFile(settings, stated{}, saved)
	}
	name, is := printable.Text(zone.Name), zone.Zone
	s := stated{
		title:   "DNS zone " + zone.Name,
		changes: []output.Change{{Action: output.Update, Kind: output.File, Name: project.File}},
	}
	if zone.ParentAdded {
		s.changes = append(s.changes, zoneAdd(is.Parent, is.Provider, ""))
		s.messages = append(s.messages, syncplan.Message{Text: fmt.Sprintf("make sure %s exists at %s: the sync does not make it", is.Parent, is.Provider)})
	}
	s.changes = append(s.changes, zoneAdd(zone.Name, is.Provider, is.Parent))
	if is.Parent == "" {
		s.messages = append(s.messages, syncplan.Message{Text: fmt.Sprintf("make sure %s exists at %s before %s is synced", name, is.Provider, cluster)})
	}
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
func Zone(c *model.Cluster, root string, settings *model.Settings, zone model.ZoneChange, added bool, sharing []string, writer ZoneWriter, saved func(model.Saved)) syncplan.Part {
	name, provider := printable.Text(zone.Name), zone.Zone.Provider
	s := stated{title: "DNS zone " + zone.Name + " for " + c.Name(), changes: dnsFiles(c, root, provider)}
	if !zone.Added {
		said := name + " is in " + project.File + " already"
		if len(sharing) > 0 {
			said += "; shared with: " + strings.Join(sharing, ", ") + ", and each cluster keeps its own records, those of " + c.Name() + " with the owner ID " + entail.Owner(c.Name(), provider)
		}
		s.messages = append(s.messages, syncplan.Message{Text: said})
	}
	if added {
		s.changes = append(s.changes, appZone(output.Field{Is: output.Known(zone.Name)}))
	} else {
		s.title = "DNS writer at " + provider
		s.messages = append(s.messages, syncplan.Message{Text: c.Name() + " has " + name + " in dns.app_zones already"})
	}
	if writer.Kept != nil {
		s.messages = append(s.messages, keptWriter(c.Name(), provider, name, writer)...)
	}
	if writer.Change != nil {
		s.changes = withSetting(s.changes, "dns.writers", provider, writer.Change.Was.Identity, writer.Change.Is.Identity)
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

func zoneAdd(name, provider, parent string) output.Change {
	var fields settingFields
	fields.add("provider", output.Value{}, output.Known(provider))
	fields.add("parent", output.Value{}, optional(parent))
	return output.Change{Action: output.Add, Kind: output.Setting, Name: "dns.zones." + name, Fields: fields}
}

func appZone(member output.Field) output.Change {
	return output.Change{Action: output.Update, Kind: output.List, Name: "dns.app_zones", Fields: []output.Field{member}}
}

// dnsFiles puts credentials first so the topology file stays with its settings.
func dnsFiles(c *model.Cluster, root, provider string) []output.Change {
	credentials := project.DNSWriterPath(c.Name(), provider)
	files := filechange.Of(root, c.Files().Changes()).Replacing(credentials)
	for i, file := range files {
		if file.Name == credentials {
			copy(files[1:], files[:i])
			files[0] = file
			break
		}
	}
	return files
}

// grantFirst says to sync before the push, where the push alone would give the cluster credentials without a grant.
func grantFirst(cluster string, change model.WriterChange) []syncplan.Message {
	if !change.Credentials || !change.Was.Listed || change.Was.Identity == change.Is.Identity {
		return nil
	}
	return []syncplan.Message{{Text: "run the sync before you push: it grants " + printable.Text(change.Is.Identity) + " the zones, and the push gives " + cluster + " the new credentials"}}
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
	s := stated{title: "DNS writer at " + provider, changes: withSetting(dnsFiles(c, root, provider), "dns.writers", provider, was.Identity, "")}
	if was.Nothing() {
		s.messages = []syncplan.Message{{Text: c.Name() + " has no writer for " + printable.Name(provider)}}
		return clusterTopology(c, s, saved), nil
	}
	grant := "any grant to its writer"
	if was.HasFile {
		keys, err := tsigKey(root, c.Name(), provider)
		if err != nil {
			return syncplan.Part{}, err
		}
		s.messages = append(s.messages, keys...)
	}
	if was.Identity != "" {
		grant = "the grants to " + printable.Text(was.Identity)
	}
	s.messages = append(s.messages, syncplan.Message{Warning: true,
		Text: fmt.Sprintf("stays at %s: the credentials and %s. autark8s deletes nothing at a provider: revoke them there", provider, grant)})
	return clusterTopology(c, s, saved), nil
}

// NoZone takes the zone from the cluster, once removal was made in memory. root is the project's, and saved gets what was written.
func NoZone(c *model.Cluster, root, zone string, removal model.AppZoneRemoval, saved func(model.Saved)) (syncplan.Part, error) {
	s := stated{title: "DNS zone " + zone + " for " + c.Name()}
	if !removal.Removed {
		s.messages = []syncplan.Message{{Text: c.Name() + " does not name " + printable.Name(zone) + " in dns.app_zones"}}
		return clusterTopology(c, s, saved), nil
	}
	provider := removal.Zone.Provider
	s.changes = append(filechange.Of(root, c.Files().Changes()), appZone(output.Field{Was: output.Known(zone)}))
	if removal.LastAtProvider && removal.Identity != "" {
		s.changes = withSetting(s.changes, "dns.writers", provider, removal.Identity, "")
		s.messages = append(s.messages, syncplan.Message{Text: c.Name() + " writes no other zone at " + provider})
	}
	if provider != "" {
		left, err := zoneLeft(c.Name(), root, zone, removal)
		if err != nil {
			return syncplan.Part{}, err
		}
		s.messages = append(s.messages, left...)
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

func exists(root, file string) (bool, error) {
	_, err := os.Stat(filepath.Join(root, file))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
