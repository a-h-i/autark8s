// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// NoSlackError says why no tenant of the project can get Slack.
type NoSlackError struct{ why string }

func (e *NoSlackError) Error() string { return e.why }

// Slack is which tenants of the project's ingest have a place in the Slack file.
type Slack struct {
	// Ingest is the ingest's cluster.
	Ingest string
	// File is the Slack file, relative to the project's root; it need not exist.
	File    string
	Tenants TenantSet
	// Keys are the places, each with whether it is filled; nil without the file.
	Keys map[string]bool
}

// ReadSlack reads who has a place in the Slack file, without an age key. It gives a NoSlackError where no tenant can get one.
func ReadSlack(root string, ingest project.Ingest) (Slack, error) {
	if err := checkSlack(root, ingest); err != nil {
		return Slack{}, err
	}
	s := Slack{Ingest: ingest.Cluster, File: path.Join(LGTMFolder(ingest.Cluster), SlackFile)}
	var err error
	if s.Tenants, err = ReadTenants(root, ingest.Cluster); err != nil {
		return s, err
	}
	s.Keys, err = SlackKeys(root, ingest.Cluster)
	return s, err
}

// checkSlack gives a NoSlackError where a webhook would do nothing for any tenant.
func checkSlack(root string, ingest project.Ingest) error {
	cluster := ingest.Cluster
	switch {
	case !ingest.Stated():
		return &NoSlackError{"the project states no ingest, so it has no tenants whose alerts could go to Slack: state one with `autark8s observability set`"}
	case cluster == "":
		return &NoSlackError{fmt.Sprintf("the project's ingest, %s, is outside the project: its tenants' alerts are set up where the ingest runs", ingest.URL)}
	case !exists(topology.ClusterFile(root, cluster)):
		return &NoSlackError{fmt.Sprintf("the ingest is the cluster %s, which the project does not have yet: add it with `autark8s cluster add %s`", cluster, cluster)}
	}
	runs, err := project.RunsLGTM(root, cluster)
	if err != nil {
		return err
	}
	if !runs {
		return &NoSlackError{fmt.Sprintf("%s does not run LGTM yet, which sends the alerts: `autark8s cluster sync %s` says what it waits for, and adds it", cluster, cluster)}
	}
	apps, err := kustomization.Folders(filepath.Join(root, "kubernetes", cluster, "apps"))
	if err != nil {
		return err
	}
	if !slices.Contains(apps, filepath.Join(root, LGTMFolder(cluster))) || !exists(filepath.Join(root, ownKustomization(root, cluster))) {
		return &NoSlackError{fmt.Sprintf("%s runs LGTM without %s, the folder of its own files for it: a webhook there would do nothing", cluster, LGTMFolder(cluster))}
	}
	return nil
}

// HasPlace says whether the name is in the Slack file.
func (s Slack) HasPlace(name string) bool {
	_, there := s.Keys[name]
	return there
}

// Names are every tenant and every name in the Slack file.
func (s Slack) Names() []string {
	return sorted(slices.Concat(s.Tenants.All, slices.Collect(maps.Keys(s.Keys))))
}

// OwnConfig is the tenant's Alertmanager config of its own, relative to the project's root, or empty.
func (s Slack) OwnConfig(tenant string) string {
	if !slices.Contains(s.Tenants.Own, tenant) {
		return ""
	}
	return path.Join(LGTMFolder(s.Ingest), configFile(tenant))
}

// SlackPlan is what a change of the tenants' places in the Slack file changes in the project.
type SlackPlan struct {
	Plan
	// Changed are the names that get a place, or lose it.
	Changed []string
	// Unchanged are the names that have a place already, or have none to lose.
	Unchanged []string
}

// ownConfigDocs says how a tenant with an Alertmanager config of its own sends to Slack.
var ownConfigDocs = release.DocsURL("") + "/runbooks/add-an-observability-tenant/#2-in-the-observability-cluster"

// ForSlackAdd plans an empty place in the Slack file for each of the tenants, and refuses them all when one can't get one.
func ForSlackAdd(ctx context.Context, env tool.Env, ingest project.Ingest, tenants []string) (SlackPlan, error) {
	return planSlack(ctx, env, ingest, tenants, true, func(s Slack, tenant string) error {
		if own := s.OwnConfig(tenant); own != "" {
			return fmt.Errorf("%s has an Alertmanager config of its own, %s, which decides where its alerts go: an empty place in %s would do nothing. How such a config sends to Slack: %s", tenant, own, s.File, ownConfigDocs)
		}
		if !slices.Contains(s.Tenants.All, tenant) {
			return fmt.Errorf("%s is no tenant of the ingest, whose tenants are %s: a cluster becomes one with its first signal, `autark8s cluster signal add <cluster> <signal>`", printable.Name(tenant), strings.Join(s.Tenants.All, ", "))
		}
		return nil
	})
}

// ForSlackRemove plans to take the names out of the Slack file, tenants or not, and the file with the last one. It refuses them all
// when one has an Alertmanager config of its own.
func ForSlackRemove(ctx context.Context, env tool.Env, ingest project.Ingest, names []string) (SlackPlan, error) {
	return planSlack(ctx, env, ingest, names, false, func(s Slack, tenant string) error {
		own := s.OwnConfig(tenant)
		switch {
		case own != "" && s.HasPlace(tenant):
			return fmt.Errorf("%s has an Alertmanager config of its own, %s, which may read its webhook: take the Slack receiver out of that config first, and then its place with `sops edit %s`", tenant, own, s.File)
		case own != "":
			return fmt.Errorf("%s has an Alertmanager config of its own, %s, which decides where its alerts go, and no place in the Slack webhooks to take out", tenant, own)
		}
		return nil
	})
}

// planSlack gives each name that refuse lets through a place in the Slack file, or takes it out, and brings their derived configs in
// line. Everything else that is derived is left to a sync, which names what it does to stored data.
func planSlack(ctx context.Context, env tool.Env, ingest project.Ingest, names []string, add bool, refuse func(Slack, string) error) (SlackPlan, error) {
	root := env.Root()
	p := SlackPlan{Plan: newPlan(root)}
	p.ingest = ingest
	// The bytes come first, so that a change of the file after this is seen when the plan is saved.
	was, err := readNow(root, path.Join(LGTMFolder(ingest.Cluster), SlackFile))
	if err != nil {
		return p, err
	}
	s, err := ReadSlack(root, ingest)
	if err != nil {
		return p, err
	}
	var refused []error
	for _, name := range sorted(names) {
		if err := refuse(s, name); err != nil {
			refused = append(refused, err)
		} else if s.HasPlace(name) == add {
			p.Unchanged = append(p.Unchanged, name)
		} else {
			p.Changed = append(p.Changed, name)
		}
	}
	if len(refused) > 0 {
		return p, errors.Join(append(refused, errors.New("nothing changed"))...)
	}
	keys, err := p.changeSlackFile(ctx, env, s, was, p.Changed, add)
	if err != nil {
		return p, err
	}
	p.noteSlack(s.Tenants, keys)
	return p, p.followSlack(names, keys)
}

// changeSlackFile plans the change of the Slack file, and returns its places after it. Only a file that stays and changes needs a key.
func (p *Plan) changeSlackFile(ctx context.Context, env tool.Env, s Slack, was []byte, names []string, add bool) (map[string]bool, error) {
	if len(names) == 0 {
		return s.Keys, nil
	}
	keys := map[string]bool{}
	maps.Copy(keys, s.Keys)
	for _, name := range names {
		if add {
			keys[name] = false
		} else {
			delete(keys, name)
		}
	}
	if len(keys) == 0 {
		return nil, p.removeSlackFile(s.File, was)
	}
	action := Create
	if was != nil {
		action = Update
		if _, err := secrets.Open(ctx, env, s.File); errors.Is(err, secrets.ErrNoKey) {
			return nil, fmt.Errorf("%s is not opened, and changing it takes an admin's key: an admin runs this. Nothing changed", s.File)
		} else if err != nil {
			return nil, unreadable(s.File, err)
		}
	}
	p.slack = slackEdit{file: s.File, was: was, names: names, add: add}
	p.Changes = append(p.Changes, Change{Path: s.File, Action: action, secret: true})
	return keys, nil
}

// removeSlackFile plans that the Slack file goes, and refuses one that is no longer what the plan read.
func (p *Plan) removeSlackFile(file string, was []byte) error {
	if err := p.compare(file, nil); err != nil {
		return err
	}
	now, err := readNow(p.root, file)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, was) {
		return fmt.Errorf("%s changed while this ran, and nothing changed: run the command again", file)
	}
	return nil
}

// followSlack brings the derived configs that the names have, and the entry of the Slack file, in line with the places it will have.
func (p *Plan) followSlack(names []string, keys map[string]bool) error {
	folder := path.Join(LGTMFolder(p.ingest.Cluster), Folder, path.Dir(configFile("")))
	entries, err := os.ReadDir(filepath.Join(p.root, folder))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, name := range names {
		// The names are compared exactly: a file system without case would open another tenant's config.
		file := path.Base(configFile(name))
		if !tenantName.MatchString(name) || !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == file }) {
			continue
		}
		rel := path.Join(folder, file)
		config, err := derivedConfig(name, name == p.ingest.Cluster, keys[name])
		if err != nil {
			return err
		}
		if err := p.compare(rel, config); err != nil {
			return err
		}
	}
	own := ownKustomization(p.root, p.ingest.Cluster)
	if keys == nil {
		return p.removeEntry(own, SlackEntry)
	}
	return p.addEntries(own, SlackEntry)
}

// slackEdit is a change of the places in the Slack file; the zero value is none.
type slackEdit struct {
	file string
	// was is the file as the plan read it, or nil when there is none.
	was   []byte
	names []string
	add   bool
}

// stage makes the changed Slack file ready.
func (e slackEdit) stage(ctx context.Context, env tool.Env) ([]secrets.Staged, error) {
	if len(e.names) == 0 {
		return nil, nil
	}
	staged, err := e.staged(ctx, env)
	if err != nil {
		return nil, err
	}
	return []secrets.Staged{staged}, nil
}

func (e slackEdit) staged(ctx context.Context, env tool.Env) (secrets.Staged, error) {
	if e.was == nil {
		places := map[string]string{}
		for _, name := range e.names {
			places[name] = ""
		}
		return stageSecret(ctx, env, e.file, "lgtm", "alertmanager-slack", "Opaque", places)
	}
	s, err := parseSecret(e.file, e.was)
	if err != nil {
		return secrets.Staged{}, err
	}
	if e.add {
		var fields []secrets.Field
		for _, name := range e.names {
			fields = append(fields, s.field(name, ""))
		}
		return secrets.Stage(ctx, env, e.file, e.was, fields...)
	}
	var gone [][]string
	for _, name := range e.names {
		if _, there := s.StringData[name]; there {
			gone = append(gone, []string{"stringData", name})
		}
		if _, there := s.Data[name]; there {
			gone = append(gone, []string{"data", name})
		}
	}
	return secrets.StageWithout(ctx, env, e.file, e.was, gone...)
}
