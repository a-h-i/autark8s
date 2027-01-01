// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// RetentionChange is what setting periods, or taking them out, did.
type RetentionChange struct {
	Was, Is  topology.Retention // the periods the scope states, before and after
	Changed  []string           // the signals whose period changed
	NoChange []string           // the signals whose period is stated already, or not stated
	Files    *Files             // holds the change of the file that states them
}

// periodsIn is where a scope's periods are stated.
type periodsIn struct {
	path []string
	read func() (topology.Retention, error)
	edit func(change func(root *yamledit.Node)) (*Files, error)
}

// SetRetention states the periods for the scope: a cluster, all clusters or the hosts. The scope's other periods stay.
func (p *Project) SetRetention(scope string, periods topology.Retention) (RetentionChange, error) {
	signals := slices.Sorted(maps.Keys(periods))
	if err := topology.CheckSignals(signals); err != nil {
		return RetentionChange{}, err
	}
	for _, signal := range signals {
		if _, err := topology.Period(periods[signal]); err != nil {
			return RetentionChange{}, fmt.Errorf("%s=%s: %w", signal, periods[signal], err)
		}
		if scope == topology.HostsTenant && !slices.Contains(topology.HostSignals(), signal) {
			return RetentionChange{}, fmt.Errorf("the hosts send no %s: their signals are %s", signal, strings.Join(topology.HostSignals(), ", "))
		}
	}
	return p.changeRetention(scope, signals,
		func(stated topology.Retention, signal string) bool { return stated[signal] != periods[signal] },
		func(root *yamledit.Node, path []string, signal string) {
			root.SetText(periods[signal], append(slices.Clone(path), signal)...)
		})
}

// UnsetRetention takes the scope's periods for the signals out, and with the last one every section that is left empty.
func (p *Project) UnsetRetention(scope string, signals ...string) (RetentionChange, error) {
	if err := topology.CheckSignals(signals); err != nil {
		return RetentionChange{}, err
	}
	return p.changeRetention(scope, signals,
		func(stated topology.Retention, signal string) bool { return stated[signal] != "" },
		func(root *yamledit.Node, path []string, signal string) {
			root.Get(append(slices.Clone(path), signal)...).Remove()
			for end := len(path); end > 0 && len(root.Get(path[:end]...).Keys()) == 0; end-- {
				root.Get(path[:end]...).Remove()
			}
		})
}

// changeRetention runs edit for each of the signals whose stated period changes.
func (p *Project) changeRetention(scope string, signals []string, changes func(topology.Retention, string) bool, edit func(*yamledit.Node, []string, string)) (RetentionChange, error) {
	var done RetentionChange
	in, err := p.periodsOf(scope)
	if err != nil {
		return done, err
	}
	if done.Was, err = in.read(); err != nil {
		return done, err
	}
	for _, signal := range slices.Compact(slices.Sorted(slices.Values(signals))) {
		if changes(done.Was, signal) {
			done.Changed = append(done.Changed, signal)
		} else {
			done.NoChange = append(done.NoChange, signal)
		}
	}
	if len(done.Changed) == 0 {
		done.Is, done.Files = done.Was, p.NewFiles()
		return done, nil
	}
	done.Files, err = in.edit(func(root *yamledit.Node) {
		for _, signal := range done.Changed {
			edit(root, in.path, signal)
		}
	})
	if err != nil {
		return done, err
	}
	done.Is, err = in.read()
	return done, err
}

// CheckRetentionScope refuses what is neither all clusters, the hosts nor a cluster of the project.
func (p *Project) CheckRetentionScope(scope string) error {
	clusters, err := p.Clusters()
	if err != nil {
		return err
	}
	if scope == topology.AllClusters || scope == topology.HostsTenant || slices.Contains(clusters, scope) {
		return nil
	}
	return fmt.Errorf("%s has no periods: give %s, %s or a cluster of the project, which has %s", printable.Name(scope),
		topology.AllClusters, topology.HostsTenant, strings.Join(clusters, ", "))
}

func (p *Project) periodsOf(scope string) (periodsIn, error) {
	if err := p.CheckRetentionScope(scope); err != nil {
		return periodsIn{}, err
	}
	if scope == topology.AllClusters || scope == topology.HostsTenant {
		settings, err := p.Settings()
		if err != nil {
			return periodsIn{}, err
		}
		return periodsIn{
			path: []string{"observability", "retention", scope},
			read: func() (topology.Retention, error) {
				clusters, hosts, err := settings.Retention()
				if scope == topology.HostsTenant {
					return hosts, err
				}
				return clusters, err
			},
			edit: settings.editObservability,
		}, nil
	}
	cluster, err := p.WholeCluster(scope)
	if err != nil {
		return periodsIn{}, err
	}
	return periodsIn{
		path: []string{"telemetry", "retention"},
		read: cluster.retention,
		edit: func(change func(root *yamledit.Node)) (*Files, error) {
			return cluster.files, cluster.edit(change, "telemetry")
		},
	}, nil
}

// editObservability plans a change of the section observability, and gives the project file with it.
func (s *Settings) editObservability(change func(root *yamledit.Node)) (*Files, error) {
	change(s.root)
	s.changed = append(s.changed, "observability")
	text, err := s.text("observability")
	if err != nil {
		return nil, err
	}
	files := s.project.NewFiles()
	files.hold(s.path, s.raw)
	files.Put(s.path, text)
	return files, nil
}
