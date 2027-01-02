// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// Provider is the change staged for one DNS account and the domain it may serve.
type Provider struct {
	Root         string
	Name         string
	Change       model.ProviderChange
	Infra        model.InfraChange
	Pinned       string
	CanMakeZones bool
}

// Part saves the driver files and sealed credentials before stating the provider.
func (p Provider) Part(settings *model.Settings, staged *model.Files, saved func(model.Saved)) (syncplan.Part, error) {
	statedDNS, err := settings.DNS()
	if err != nil {
		return syncplan.Part{}, err
	}
	s := stated{
		title:    "DNS provider " + p.Name,
		changes:  p.changes(staged.Changes(), settings.Dirty()),
		messages: p.messages(statedDNS),
	}
	return s.part(project.File, staged.Dirty() || settings.Dirty(), providerFiles{staged, settings}, saved), nil
}

type providerFiles struct {
	staged   *model.Files
	settings *model.Settings
}

func (f providerFiles) Check() error {
	if err := f.staged.Check(); err != nil {
		return err
	}
	return f.settings.Check()
}

func (f providerFiles) Save() (model.Saved, error) {
	saved, err := f.staged.Save()
	if err == nil {
		// Recheck the project file after writing the credentials.
		var last model.Saved
		last, err = f.settings.SaveFile()
		saved.Changed = append(saved.Changed, last.Changed...)
	}
	if err == nil {
		return saved, nil
	}
	if saved.Empty() {
		return saved, fmt.Errorf("%w\nnothing changed", err)
	}
	return saved, fmt.Errorf("%w\n%s does not state the provider yet: run the same command again", err, project.File)
}

func (p Provider) changes(files model.Saved, settingsChanged bool) []output.Change {
	var changes []output.Change
	driver := dns.Executable(p.Change.Is.Driver)
	pin := output.Field{Name: driver, Is: output.Known(p.Pinned)}
	if p.Pinned == "" {
		pin = output.Field{Name: "driver", Is: output.Known(driver)}
	}
	credentials := p.Change.Is.Credentials
	for _, name := range []string{"mise.toml", "mise.lock"} {
		if slices.Contains(files.Changed, filepath.Join(p.Root, name)) {
			changes = append(changes, output.Change{Action: output.Update, Kind: output.File, Name: name, Fields: []output.Field{pin}})
		}
	}
	path := filepath.Join(p.Root, credentials)
	switch {
	case slices.Contains(files.Created, path):
		changes = append(changes, output.Change{Action: output.Add, Kind: output.File, Name: credentials})
	case slices.Contains(files.Changed, path):
		changes = append(changes, output.Change{Action: output.Replace, Kind: output.File, Name: credentials})
	}
	if !settingsChanged {
		return changes
	}
	changes = append(changes, output.Change{Action: output.Update, Kind: output.File, Name: project.File})
	provider := output.Change{Action: output.Add, Kind: output.Setting, Name: "dns.providers." + p.Name, Fields: p.fields()}
	if p.Change.Replaced {
		provider.Action = output.Update
	}
	if !p.Change.Replaced || len(provider.Fields) > 0 {
		changes = append(changes, provider)
	}
	return append(changes, infraChanges(p.Infra)...)
}

func (p Provider) fields() []output.Field {
	was, is := p.Change.Was, p.Change.Is
	var fields settingFields
	fields.add("driver", optional(was.Driver), optional(is.Driver))
	names := slices.Concat(slices.Collect(maps.Keys(was.Settings)), slices.Collect(maps.Keys(is.Settings)))
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		fields.add("settings."+name, settingValue(was.Settings[name]), settingValue(is.Settings[name]))
	}
	fields.add("credentials", optional(was.Credentials), optional(is.Credentials))
	fields.add("image", optional(was.Image), optional(is.Image))
	return fields
}

type settingFields []output.Field

func (fields *settingFields) add(name string, was, is output.Value) {
	if was != is {
		*fields = append(*fields, output.Field{Name: name, Was: was, Is: is})
	}
}

func optional(s string) output.Value {
	if s == "" {
		return output.Value{}
	}
	return output.Known(s)
}

func settingValue(v any) output.Value {
	if v == nil {
		return output.Value{}
	}
	return output.Known(fmt.Sprint(v))
}

func infraChanges(c model.InfraChange) []output.Change {
	var changes []output.Change
	if c.ParentAdded {
		changes = append(changes, output.Change{Action: output.Add, Kind: output.Setting, Name: "dns.zones." + c.Parent, Fields: []output.Field{{Name: "provider", Is: output.Known(c.Provider)}}})
	}
	if c.Changes() {
		var fields settingFields
		fields.add("zone", optional(c.WasZone), optional(c.Zone))
		fields.add("provider", optional(c.WasProvider), optional(c.Provider))
		fields.add("parent", optional(c.WasParent), optional(c.Parent))
		changes = append(changes, output.Change{Action: output.Update, Kind: output.Setting, Name: "dns.infra", Fields: fields})
	}
	if c.ZoneWasProvider != "" {
		changes = append(changes, output.Change{Action: output.Update, Kind: output.Setting, Name: "dns.zones." + c.Zone, Fields: []output.Field{{Name: "provider", Was: output.Known(c.ZoneWasProvider), Is: output.Known(c.Provider)}}})
	}
	return changes
}

func (p Provider) messages(stated project.DNS) []syncplan.Message {
	var messages []syncplan.Message
	if was := p.Change.Was.Credentials; p.Change.Replaced && was != p.Change.Is.Credentials {
		messages = append(messages, syncplan.Message{Text: fmt.Sprintf("%s uses %s now, and %s is still there", p.Name, p.Change.Is.Credentials, was)})
	}
	if p.Infra.ParentAdded {
		messages = append(messages, syncplan.Message{Text: fmt.Sprintf("%s is assumed to exist at %s", p.Infra.Parent, p.Name)})
	}
	if line := effects.Resent(p.Infra.Resent); line != "" {
		messages = append(messages, syncplan.Message{Text: line, Warning: true})
	}
	infra := stated.Infra
	switch {
	case infra.Provider == "":
		messages = append(messages, syncplan.Message{Text: fmt.Sprintf("no provider serves the project's domain: `autark8s dns infra set --zone <domain> --provider %s` has this one do it", p.Name)})
	case p.Infra.Provider != "" && infra.Parent == "":
		messages = append(messages, syncplan.Message{Text: fmt.Sprintf("make sure %s exists at %s and is delegated before the first cluster sync", infra.Zone, p.Name)})
	case infra.Provider == p.Name && infra.Parent != "" && !p.CanMakeZones:
		messages = append(messages, syncplan.Message{Warning: true, Stderr: true, Text: fmt.Sprintf("%s can't make zones, so cluster sync will not make %s at %s or delegate it from %s: make the zone and its delegation by hand", dns.Executable(p.Change.Is.Driver), infra.Zone, p.Name, infra.Parent)})
	}
	return messages
}

// Next puts writer repairs before the syncs that take their credentials.
func (p Provider) Next() output.Next {
	var next output.Next
	change := p.Change
	otherDriver := change.Was.Driver != change.Is.Driver
	sync := slices.Clone(p.Infra.Clusters)
	if otherDriver || change.Was.Image != change.Is.Image || !maps.Equal(change.Was.Settings, change.Is.Settings) {
		for _, user := range change.Users {
			sync = append(sync, user.Cluster)
			if change.Replaced && otherDriver && user.Writer.HasFile {
				next = append(next, output.Instruction{Command: "autark8s cluster dns writer add " + user.Cluster + " " + p.Name, Condition: "the writer still has the old driver's credentials"})
			}
		}
	}
	slices.Sort(sync)
	for _, cluster := range slices.Compact(sync) {
		next = append(next, output.Instruction{Command: "autark8s cluster sync " + cluster})
	}
	if !change.Replaced && len(sync) == 0 {
		next = append(next, output.Instruction{Action: "add a cluster with `autark8s cluster add <cluster>`, or an app zone with `autark8s dns zone add <zone> --provider " + p.Name + "`"})
	}
	return next
}
