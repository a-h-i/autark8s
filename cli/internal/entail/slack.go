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
	"github.com/a-h-i/autark8s/cli/internal/model"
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

// SlackChange is a change of the tenants' places in the Slack file, which Files holds with the file's entry in the kustomization.
type SlackChange struct {
	// Slack is the project before the change.
	Slack
	// Changed are the names that get a place, or lose it.
	Changed []string
	// Unchanged are the names that have a place already, or have none to lose.
	Unchanged []string
	// Cut are the names whose derived config reads a webhook that goes, until a sync writes it anew.
	Cut   []string
	Files *model.Files
}

// ownConfigDocs says how a tenant with an Alertmanager config of its own sends to Slack.
var ownConfigDocs = release.DocsURL("") + "/runbooks/add-an-observability-tenant/#2-in-the-observability-cluster"

// AddSlack makes an empty place in the Slack file for each of the tenants in memory, and refuses them all when one can't get one.
func AddSlack(ctx context.Context, env tool.Env, ingest project.Ingest, tenants []string) (SlackChange, error) {
	return changeSlack(ctx, env, ingest, tenants, true, func(s Slack, tenant string) error {
		if own := s.OwnConfig(tenant); own != "" {
			return fmt.Errorf("%s has an Alertmanager config of its own, %s, which decides where its alerts go: an empty place in %s would do nothing. How such a config sends to Slack: %s", tenant, own, s.File, ownConfigDocs)
		}
		if !slices.Contains(s.Tenants.All, tenant) {
			return fmt.Errorf("%s is no tenant of the ingest, whose tenants are %s: a cluster becomes one with its first signal, `autark8s cluster signal add <cluster> <signal>`", printable.Name(tenant), strings.Join(s.Tenants.All, ", "))
		}
		return nil
	})
}

// RemoveSlack takes the names out of the Slack file in memory, tenants or not, and the file with the last one. It refuses them all
// when one has an Alertmanager config of its own.
func RemoveSlack(ctx context.Context, env tool.Env, ingest project.Ingest, names []string) (SlackChange, error) {
	return changeSlack(ctx, env, ingest, names, false, func(s Slack, tenant string) error {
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

// changeSlack gives each name that refuse lets through a place in the Slack file, or takes it out. The derived configs are left to a sync.
func changeSlack(ctx context.Context, env tool.Env, ingest project.Ingest, names []string, add bool, refuse func(Slack, string) error) (SlackChange, error) {
	root := env.Root()
	p := newPlan(root)
	c := SlackChange{Files: p.files}
	// The bytes come first, so that a change of the file after this is seen when the files are saved.
	was, err := p.text(path.Join(LGTMFolder(ingest.Cluster), SlackFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return c, err
	}
	if c.Slack, err = ReadSlack(root, ingest); err != nil {
		return c, err
	}
	var refused []error
	for _, name := range sorted(names) {
		if err := refuse(c.Slack, name); err != nil {
			refused = append(refused, err)
		} else if c.HasPlace(name) == add {
			c.Unchanged = append(c.Unchanged, name)
		} else {
			c.Changed = append(c.Changed, name)
		}
	}
	if len(refused) > 0 {
		return c, errors.Join(append(refused, errors.New("nothing changed"))...)
	}
	if len(c.Changed) == 0 {
		return c, nil
	}
	own := ownKustomization(root, ingest.Cluster)
	if add {
		text, err := c.withPlaces(ctx, env, was)
		if err != nil {
			return c, err
		}
		p.files.Put(filepath.Join(root, c.File), text)
		return c, p.addEntries(own, SlackEntry)
	}
	if c.Cut, err = c.readers(root); err != nil {
		return c, err
	}
	if len(c.Changed) == len(c.Keys) {
		p.files.Remove(filepath.Join(root, c.File))
		return c, p.removeEntry(own, SlackEntry)
	}
	text, err := c.withoutPlaces(ctx, env, was)
	if err != nil {
		return c, err
	}
	p.files.Put(filepath.Join(root, c.File), text)
	return c, nil
}

// withPlaces is the Slack file with an empty place for each name that gets one. was is its text, or nil when there is none.
func (c SlackChange) withPlaces(ctx context.Context, env tool.Env, was []byte) ([]byte, error) {
	if was == nil {
		places := map[string]string{}
		for _, name := range c.Changed {
			places[name] = ""
		}
		document, fields := newSecret("lgtm", "alertmanager-slack", "Opaque", places)
		return secrets.Sealed(ctx, env, c.File, document, fields...)
	}
	s, err := parseSecret(c.File, was)
	if err != nil {
		return nil, err
	}
	var fields []secrets.Field
	for _, name := range c.Changed {
		fields = append(fields, s.field(name, ""))
	}
	text, err := secrets.Changed(ctx, env, c.File, was, fields)
	return text, c.notChanged(ctx, env, err)
}

// withoutPlaces is the Slack file, whose text was is, without the names that lose their place.
func (c SlackChange) withoutPlaces(ctx context.Context, env tool.Env, was []byte) ([]byte, error) {
	s, err := parseSecret(c.File, was)
	if err != nil {
		return nil, err
	}
	var gone [][]string
	for _, name := range c.Changed {
		if _, there := s.StringData[name]; there {
			gone = append(gone, []string{"stringData", name})
		}
		if _, there := s.Data[name]; there {
			gone = append(gone, []string{"data", name})
		}
	}
	text, err := secrets.Changed(ctx, env, c.File, was, nil, gone...)
	return text, c.notChanged(ctx, env, err)
}

// notChanged is the error of a change of the Slack file, with the way out where the file itself can't be opened.
func (c SlackChange) notChanged(ctx context.Context, env tool.Env, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, secrets.ErrNoKey) {
		return fmt.Errorf("%s is not opened, and changing it takes an admin's key: an admin runs this. Nothing changed", c.File)
	}
	if _, broken := secrets.Open(ctx, env, c.File); broken != nil {
		return unreadable(c.File, broken)
	}
	return fmt.Errorf("%s is not changed: %w", c.File, err)
}

// readers are the changed names whose derived config sends to Slack.
func (c SlackChange) readers(root string) ([]string, error) {
	folder := path.Join(LGTMFolder(c.Ingest), Folder)
	derived, err := configsIn(root, path.Join(folder, OwnConfigs))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range c.Changed {
		if !slices.Contains(derived, name) {
			continue
		}
		config, err := os.ReadFile(filepath.Join(root, folder, configFile(name)))
		if err != nil {
			return nil, err
		}
		if bytes.Contains(config, []byte("slack_configs:")) {
			names = append(names, name)
		}
	}
	return names, nil
}
