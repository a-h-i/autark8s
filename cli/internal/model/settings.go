// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Settings is the project file, held to be changed and saved.
type Settings struct {
	project *Project
	path    string
	raw     []byte // the file as it was read, or last saved
	yaml    *yamledit.File
	root    *yamledit.Node
	changed []string // the sections a change touched
}

// AdminRemoved is what removing an admin did.
type AdminRemoved struct {
	Removed   bool     // false when the project had no such admin
	HadAgeKey bool     // the admin could decrypt the secrets, or it can't be told
	Left      []string // the admins that stay, by name
}

// IngestChange is the ingest a change replaces, and the address telemetry was sent to and is.
type IngestChange struct {
	From    project.Ingest
	Was, Is string
}

// Settings reads the project file, once, and refuses what is not one YAML document.
func (p *Project) Settings() (*Settings, error) {
	if p.settings != nil {
		return p.settings, nil
	}
	path := filepath.Join(p.root, project.File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(file.Docs()) > 1 {
		return nil, fmt.Errorf("%s: expected one YAML document", path)
	}
	p.settings = &Settings{project: p, path: path, raw: raw, yaml: file, root: file.Docs()[0]}
	return p.settings, nil
}

// uses refuses an unknown field at the top of the file and a fault in the sections, and notes one in any other.
func (s *Settings) uses(sections ...string) error {
	if err := s.known(); err != nil {
		return err
	}
	text, err := s.text(sections...)
	if err != nil {
		return err
	}
	s.project.unused(project.File, topology.CheckOtherSettings(text, sections...))
	return nil
}

// known refuses an unknown field at the top of the file.
func (s *Settings) known() error { return topology.CheckKnownSettings(s.raw) }

// repairs notes an unknown field at the top of the file and a fault outside the sections, and refuses neither.
func (s *Settings) repairs(sections ...string) {
	s.project.unused(project.File, topology.CheckKnownSettings(s.raw))
	s.project.unused(project.File, topology.CheckOtherSettings(s.raw, sections...))
}

// Keys are the admins' and the clusters' keys, which the secrets are encrypted to.
func (s *Settings) Keys() (project.Keys, error) {
	if err := s.uses("admins", "clusters"); err != nil {
		return project.Keys{}, err
	}
	return project.ParseKeys(s.root)
}

// KeyProblems lists what is wrong with the admins' SSH keys, and with the admins' and the clusters' age keys. Without a
// problem in a key, it refuses any other fault in their sections.
func (s *Settings) KeyProblems(ssh, age bool) ([]string, error) {
	if err := topology.CheckKnownSettings(s.raw); err != nil {
		return nil, err
	}
	parse, used := project.ParseAdminKeys, []string{"admins"}
	if age {
		parse, used = project.ParseKeys, append(used, "clusters")
	}
	keys, err := parse(s.root)
	if err != nil {
		return nil, err
	}
	s.project.unused(project.File, topology.CheckOtherSettings(s.raw, used...))
	var problems []string
	if ssh {
		problems = append(problems, keys.SSHProblems()...)
	}
	if age {
		problems = append(problems, keys.AgeProblems()...)
	}
	if len(problems) > 0 {
		return problems, nil
	}
	return nil, topology.CheckSettings(s.raw, used...)
}

// Admins are the admins' names, sorted. Nothing of the file is judged, so that an admin can be named for a repair.
func (s *Settings) Admins() ([]string, error) {
	keys, err := project.ParseAdminKeys(s.root)
	return slices.Sorted(maps.Keys(keys.Admins)), err
}

// Retention is how long the telemetry of the clusters and of the hosts is kept.
func (s *Settings) Retention() (clusters, hosts topology.Retention, err error) {
	if err := s.uses("observability"); err != nil {
		return nil, nil, err
	}
	return project.ParseRetention(s.root)
}

// AddAdmin gives the admin those of the keys it lacks, and returns them.
func (s *Settings) AddAdmin(name string, given project.AdminKeys) (project.AdminKeys, error) {
	parse, used := project.ParseAdminKeys, []string{"admins"}
	if given.Age != "" {
		parse, used = project.ParseKeys, append(used, "clusters")
	}
	if err := s.uses(used...); err != nil {
		return project.AdminKeys{}, err
	}
	keys, err := parse(s.root)
	if err != nil {
		return project.AdminKeys{}, err
	}
	added, err := keys.Claim(name, given)
	if err != nil {
		return project.AdminKeys{}, err
	}
	if added.SSH != "" {
		s.set("admins", added.SSH, name, "ssh_key")
	}
	if added.Age != "" {
		s.set("admins", added.Age, name, "age_key")
	}
	_, err = s.text("admins")
	return added, err
}

// RemoveAdmin takes the admin out, without judging what it takes out. The last admin with an age key stays: nobody could
// decrypt after.
func (s *Settings) RemoveAdmin(name string) (AdminRemoved, error) {
	var file struct {
		Admins map[string]any `yaml:"admins"`
	}
	if err := s.root.Decode(&file); err != nil {
		return AdminRemoved{}, fmt.Errorf("%s: %w", project.File, err)
	}
	hadAgeKey, err := project.CheckRemoval(s.root, name)
	if err != nil {
		return AdminRemoved{}, err
	}
	_, there := file.Admins[name]
	if there {
		s.root.Get("admins", name).Remove()
		s.changed = append(s.changed, "admins")
		delete(file.Admins, name)
	}
	if _, err := s.text("admins"); err != nil {
		return AdminRemoved{}, err
	}
	keys, err := project.ParseAdminKeys(s.root)
	if err != nil {
		return AdminRemoved{}, err
	}
	used := []string{"admins"}
	if keys.AnAdminDecrypts() {
		// The secrets are encrypted to the clusters' keys too.
		used = append(used, "clusters")
		if err := topology.CheckSettings(s.raw, "clusters"); err != nil {
			return AdminRemoved{}, err
		}
	}
	s.repairs(used...)
	return AdminRemoved{Removed: there, HadAgeKey: hadAgeKey, Left: slices.Sorted(maps.Keys(file.Admins))}, nil
}

// SetClusterKey states the cluster's age key, which its own secrets are encrypted to.
func (s *Settings) SetClusterKey(cluster, ageKey string) error {
	if err := s.uses("clusters"); err != nil {
		return err
	}
	s.set("clusters", ageKey, cluster, "age_key")
	_, err := s.text("clusters")
	return err
}

// DefaultState is the backend of a new cluster that is given none, or nil when the project states none.
func (s *Settings) DefaultState() (*project.StateBackend, error) {
	if err := s.known(); err != nil {
		return nil, err
	}
	state, err := project.ParseState(s.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", project.File, err)
	}
	return state.Default, s.uses("state")
}

// SetDefaultState states the backend of a new cluster that is given none.
func (s *Settings) SetDefaultState(to project.StateBackend) error {
	if err := s.uses("state"); err != nil {
		return err
	}
	s.set("state", to, "default")
	_, err := s.text("state")
	return err
}

// Repo is the project's repository, and fails when the file names none.
func (s *Settings) Repo() (project.Repo, error) {
	if err := topology.CheckKnownSettings(s.raw); err != nil {
		return project.Repo{}, err
	}
	repo, err := project.ParseRepo(s.root)
	if err != nil {
		return project.Repo{}, err
	}
	return repo, s.uses("repo")
}

// ReplacedRepo is the repository as the file has it, for a command that states it anew: its URL is not judged.
func (s *Settings) ReplacedRepo() (project.StatedRepo, error) {
	return project.ParseStatedRepo(s.root)
}

// SetRepo states the repository, and judges the section as it leaves it.
func (s *Settings) SetRepo(to project.Repo) error {
	from, err := project.ParseStatedRepo(s.root)
	if err != nil {
		return err
	}
	if from.URL != to.URL.String() {
		s.set("repo", to.URL.String(), "url")
	}
	if !slices.Equal(from.KnownHosts, to.KnownHosts) {
		s.set("repo", append([]string{}, to.KnownHosts...), "known_hosts")
	}
	if _, err := s.text("repo"); err != nil {
		return err
	}
	s.repairs("repo")
	return nil
}

// Ingest is where the project's telemetry goes. It also judges the other sections the command uses.
func (s *Settings) Ingest(others ...string) (project.Ingest, error) {
	if err := s.known(); err != nil {
		return project.Ingest{}, err
	}
	read := func() (project.Ingest, error) { return project.StatedIngest(s.project.root, s.root) }
	if slices.Contains(s.changed, "observability") {
		read = func() (project.Ingest, error) { return project.ParseIngest(s.root) }
	}
	ingest, err := read()
	if err != nil {
		return project.Ingest{}, err
	}
	return ingest, s.uses(append(others, "observability")...)
}

// Certificates are the certificate issuers the project declares.
func (s *Settings) Certificates() (project.Certificates, error) {
	certificates, err := project.ParseCertificates(os.ReadFile, s.project.root, s.root)
	if err != nil {
		return certificates, err
	}
	return certificates, s.uses("certificates")
}

// HostIngest is where the project's hosts send their telemetry: the ingest, and the address, which is empty when they send nowhere. It
// also judges the other sections the command uses.
func (s *Settings) HostIngest(others ...string) (ingest project.Ingest, address string, err error) {
	if err := s.known(); err != nil {
		return ingest, "", err
	}
	dns, err := project.ParseDNS(s.root)
	if err != nil {
		return ingest, "", err
	}
	if address, err = project.HostIngestAddress(s.project.root, s.root, dns.Infra.Zone); err != nil {
		return ingest, "", err
	}
	if ingest, err = project.ParseIngest(s.root); err != nil {
		return ingest, "", err
	}
	return ingest, address, s.uses(append(others, "dns", "observability")...)
}

// HostSettings is what the project file states for its hosts.
type HostSettings struct {
	// SSHKeys are the admins' keys, each with the admin's name behind it, in the order of the file.
	SSHKeys []string
	// TrustRoots are the certificates trust.roots lists, as PEM with the lines of their files.
	TrustRoots string
	// Resolvers are the project's own for hosts; nil when it states none.
	Resolvers []string
	// Ingest and IngestAddress are as HostIngest gives them.
	Ingest        project.Ingest
	IngestAddress string
}

// ForHosts is what the settings state for the project's hosts.
func (s *Settings) ForHosts() (used HostSettings, err error) {
	if err := s.known(); err != nil {
		return used, err
	}
	var roots any
	if err := s.root.Get("trust", "roots").Decode(&roots); err != nil {
		return used, fmt.Errorf("%s: trust.roots: %w", project.File, err)
	}
	if used.TrustRoots, err = trustroots.Inventory(s.project.read.Text, s.project.root, roots); err != nil {
		return used, err
	}
	if used.Ingest, used.IngestAddress, err = s.HostIngest("admins", "trust"); err != nil {
		return used, err
	}
	keys, err := project.ParseAdminKeys(s.root)
	if err != nil {
		return used, err
	}
	for _, name := range s.root.Get("admins").Keys() {
		if key := keys.Admins[name].SSHKey; key != "" {
			used.SSHKeys = append(used.SSHKeys, key+" "+name)
		}
	}
	var resolvers *struct {
		Primary   string `yaml:"primary"`
		Secondary string `yaml:"secondary"`
	}
	if err := s.root.Get("dns", "default", "host").Decode(&resolvers); err != nil {
		return used, fmt.Errorf("%s: dns.default.host: %w", project.File, err)
	}
	if resolvers != nil {
		used.Resolvers = []string{resolvers.Primary, resolvers.Secondary}
	}
	return used, nil
}

// SetIngest states the ingest. The name of the cluster it replaces is not judged.
func (s *Settings) SetIngest(to project.Ingest) (IngestChange, error) {
	if err := to.Check(); err != nil {
		return IngestChange{}, err
	}
	if err := topology.CheckKnownSettings(s.raw); err != nil {
		return IngestChange{}, err
	}
	from, err := project.ReplacedIngest(s.project.root, s.root)
	if err != nil {
		return IngestChange{}, err
	}
	used := []string{"observability"}
	dns, err := project.ParseDNS(s.root)
	if to.URL == "" {
		used = append(used, "dns")
		if err != nil {
			return IngestChange{}, err
		}
	}
	change := IngestChange{From: from}
	change.Was, _ = from.Address(dns.Infra.Zone) // no address without the zone, which the change may be the way out of
	if change.Is, err = to.Address(dns.Infra.Zone); err != nil {
		return IngestChange{}, err
	}
	if err := topology.CheckSettings(s.raw, used[1:]...); err != nil {
		return IngestChange{}, err
	}
	if err := s.stateIngest(from, to); err != nil {
		return IngestChange{}, err
	}
	s.project.unused(project.File, topology.CheckOtherSettings(s.raw, used...))
	return change, nil
}

// UnsetIngest takes the ingest out. The name of its cluster is not judged.
func (s *Settings) UnsetIngest() (IngestChange, error) {
	if err := s.known(); err != nil {
		return IngestChange{}, err
	}
	from, err := project.ReplacedIngest(s.project.root, s.root)
	if err != nil {
		return IngestChange{}, err
	}
	dns, _ := project.ParseDNS(s.root) // only for the address it was
	change := IngestChange{From: from}
	change.Was, _ = from.Address(dns.Infra.Zone)
	if err := s.stateIngest(from, project.Ingest{}); err != nil {
		return IngestChange{}, err
	}
	s.project.unused(project.File, topology.CheckOtherSettings(s.raw, "observability"))
	return change, nil
}

func (s *Settings) stateIngest(from, to project.Ingest) error {
	if from != to {
		s.edit("observability", func() { to.StateIn(s.root) })
	}
	_, err := s.text("observability")
	return err
}

// set puts value at the path of keys in the section.
func (s *Settings) set(section string, value any, keys ...string) {
	s.edit(section, func() { s.root.Set(value, append([]string{section}, keys...)...) })
}

// edit makes the change of the section, and notes the section as changed unless it states what it did before. One that YAML can't hold
// counts as a change, so that text gives its error.
func (s *Settings) edit(section string, change func()) {
	var was, is any
	before := s.root.Get(section).Decode(&was)
	change()
	after := s.root.Get(section).Decode(&is)
	_, faulty := s.yaml.Bytes()
	if before != nil || after != nil || faulty != nil || !reflect.DeepEqual(was, is) {
		s.changed = append(s.changed, section)
	}
}

// text is the file as the changes leave it, when the sections in it pass their rules.
func (s *Settings) text(sections ...string) ([]byte, error) {
	text := s.raw
	if len(s.changed) > 0 {
		var err error
		if text, err = s.yaml.Bytes(); err != nil {
			return nil, fmt.Errorf("%s: %w", project.File, err)
		}
	}
	return text, topology.CheckSettings(text, sections...)
}

// Save writes the changed file, unless it changed since it was read; with nothing changed it writes nothing.
func (s *Settings) Save() error { return s.save(func() {}) }

// SaveFile is Save, and gives the path it wrote.
func (s *Settings) SaveFile() (Saved, error) {
	changes := s.Changes()
	if err := s.Save(); err != nil {
		return Saved{}, err
	}
	return changes, nil
}

// Changes are the paths of what a Save would do.
func (s *Settings) Changes() Saved {
	if !s.Dirty() {
		return Saved{}
	}
	return Saved{Changed: []string{s.path}}
}

// Dirty says there is a change to save.
func (s *Settings) Dirty() bool { return len(s.changed) > 0 }

// Check is what Save refuses, without writing: a changed section that breaks a rule, and a file that changed since it was read.
func (s *Settings) Check() error {
	_, err := s.checked()
	return err
}

// checked is the file as the changes leave it, once nothing of it is refused.
func (s *Settings) checked() ([]byte, error) {
	text, err := s.text(s.changed...)
	if err != nil {
		return nil, err
	}
	return text, s.checkUnchanged()
}

// save is Save, and calls begin once nothing is refused any more, just before it writes.
func (s *Settings) save(begin func()) error {
	if !s.Dirty() {
		return nil
	}
	text, err := s.checked()
	if err != nil {
		return err
	}
	begin()
	if err := replace(s.path, text); err != nil {
		return err
	}
	s.raw, s.changed = text, nil
	return nil
}

// checkUnchanged refuses a file that is no longer the text it was read or saved as.
func (s *Settings) checkUnchanged() error {
	if now, err := os.ReadFile(s.path); err != nil || !bytes.Equal(now, s.raw) {
		return errors.Join(fmt.Errorf("%s changed while this ran, and is kept as it is now: run this again", project.File), err)
	}
	return nil
}

// SaveWithSecrets is Save, and then brings the secrets in line with the keys, unless no admin has an age key: such a project
// has no secrets. saved says the file was written, also when the secrets then fail.
func (s *Settings) SaveWithSecrets(ctx context.Context, env tool.Env) (synced project.SecretsSync, saved bool, err error) {
	held, err := project.ParseAdminKeys(s.root)
	if err != nil {
		return synced, false, err
	}
	saved = len(s.changed) > 0
	if err := s.Save(); err != nil {
		return synced, false, err
	}
	if !held.AnAdminDecrypts() {
		return synced, saved, nil
	}
	keys, err := s.Keys()
	if err == nil {
		err = s.checkUnchanged()
	}
	if err == nil {
		synced, err = project.SyncSecrets(ctx, env, keys)
	}
	if err != nil && saved {
		are, next := "are not", "then run"
		if ctx.Err() != nil {
			are, next = "may not be", "run"
		}
		err = fmt.Errorf("%s changed, but the secrets %s in line with it: %w; %s `autark8s secret sync`", project.File, are, err, next)
	}
	return synced, saved, err
}
