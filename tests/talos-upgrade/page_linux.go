// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/tests/cluster"
	"github.com/a-h-i/autark8s/tests/harness"
)

func plan(r io.Reader, hosts map[string]string, target string) error {
	var p struct {
		Changes []struct {
			Address, Deposed string
			Previous         string `json:"previous_address"`
			Change           struct {
				Actions       []string
				Before, After struct{ Image string }
				Importing     json.RawMessage
			}
		} `json:"resource_changes"`
	}
	if err := json.NewDecoder(r).Decode(&p); err != nil {
		return errors.New("unreadable OpenTofu plan")
	}
	want := map[string]string{}
	for n, h := range hosts {
		host := fmt.Sprintf("module.host[%q]", h)
		want[host+".libvirt_volume.talos_iso"] = "replace"
		want[host+fmt.Sprintf(".module.vm[%q].terraform_data.config_iso", n)] = "replace"
		want[fmt.Sprintf("module.cluster.module.talos_cluster.talos_machine.this[%q]", n)] = "update"
	}
	for _, row := range p.Changes {
		c := row.Change
		if row.Deposed != "" || row.Previous != "" || c.Importing != nil {
			return errors.New("unexpected move, import or deposed object")
		}
		switch strings.Join(c.Actions, ",") {
		case "no-op", "read":
			continue
		case "update":
			if want[row.Address] != "update" || c.Before.Image == c.After.Image || !strings.HasSuffix(c.After.Image, ":"+target) {
				return errors.New("expected only machine updates to the target image")
			}
		case "delete,create", "create,delete":
			if want[row.Address] != "replace" {
				return errors.New("unexpected replacement outside the install and config ISOs")
			}
		default:
			return errors.New("unexpected OpenTofu action")
		}
		delete(want, row.Address)
	}
	if len(want) != 0 {
		return fmt.Errorf("plan missing %d changes", len(want))
	}
	return nil
}

func blockers(raw string) error {
	var list struct {
		Items []struct {
			Kind     string
			Status   struct{ DisruptionsAllowed int }
			Webhooks []struct {
				Rules []struct{ APIGroups, Operations, Resources []string }
			}
		}
	}
	if json.Unmarshal([]byte(raw), &list) != nil || list.Items == nil {
		return errors.New("unreadable drain preflight")
	}
	for _, item := range list.Items {
		switch item.Kind {
		case "PodDisruptionBudget":
			if item.Status.DisruptionsAllowed <= 0 {
				return errors.New("a disruption budget allows no disruptions")
			}
		case "ValidatingWebhookConfiguration":
			for _, hook := range item.Webhooks {
				for _, rule := range hook.Rules {
					matches := func(values []string, v string) bool {
						return slices.Contains(values, v) || slices.Contains(values, "*")
					}
					if !matches(rule.APIGroups, "") || !matches(rule.Operations, "CREATE") {
						continue
					}
					for _, r := range rule.Resources {
						switch r {
						case "pods/eviction", "pods/*", "*/eviction", "*/*":
							return errors.New("a validating webhook can block evictions")
						}
					}
				}
			}
		default:
			return errors.New("unexpected drain preflight object")
		}
	}
	return nil
}

func workloads(raw string) (map[string]time.Time, error) {
	var list struct {
		Items []struct {
			Kind string
			Spec struct {
				NodeName string
				Replicas int
			}
			Status struct {
				Phase                                              string
				ReadyReplicas, NumberReady, DesiredNumberScheduled int
				Conditions                                         []struct {
					Type, Status       string
					LastTransitionTime time.Time
				}
			}
		}
	}
	if json.Unmarshal([]byte(raw), &list) != nil {
		return nil, errors.New("unreadable workloads")
	}
	latest := map[string]time.Time{}
	var problem error
	for _, item := range list.Items {
		s := item.Status
		switch item.Kind {
		case "Pod":
			if s.Phase == "Succeeded" || s.Phase == "Failed" {
				continue
			}
			name := item.Spec.NodeName
			var at time.Time
			for _, c := range s.Conditions {
				if c.Type == "Ready" && c.Status == "True" {
					at = c.LastTransitionTime
				}
			}
			if name == "" || s.Phase != "Running" || at.IsZero() {
				problem = errors.New("active pod not Ready")
				continue
			}
			if at.After(latest[name]) {
				latest[name] = at
			}
		case "Deployment", "StatefulSet":
			if s.ReadyReplicas != item.Spec.Replicas {
				problem = fmt.Errorf("%s missing Ready replicas", item.Kind)
			}
		case "DaemonSet":
			if s.NumberReady != s.DesiredNumberScheduled {
				problem = errors.New("DaemonSet missing Ready pods")
			}
		default:
			return nil, errors.New("unexpected workload kind")
		}
	}
	if len(latest) == 0 {
		return latest, errors.New("no active Ready pods")
	}
	return latest, problem
}

func (s *stage) pods(ctx context.Context) (map[string]time.Time, error) {
	raw, err := s.kubectl(ctx, "get", "pods,deployments.apps,statefulsets.apps,daemonsets.apps", "-A", "-o", "json")
	if err != nil {
		return nil, err
	}
	return workloads(raw)
}

func (s *stage) ready(ctx context.Context, through string) error {
	last := slices.Index(nodes, through)
	if last < 0 && through != "before" {
		return errors.New("unknown machine")
	}
	versions := map[string]string{}
	for i, name := range nodes {
		versions[name] = s.from
		if i <= last {
			versions[name] = s.target
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 22*time.Minute)
	defer cancel()
	return harness.Wait(ctx, 5*time.Second, func(ctx context.Context) harness.Answer {
		raw, err := s.kubectl(ctx, "get", "--raw=/api/v1/nodes")
		if err != nil {
			return harness.CouldNotAsk(err.Error())
		}
		if _, err = cluster.ReadyNodes(raw, versions); err != nil {
			return harness.No(err.Error())
		}
		latest, err := s.pods(ctx)
		if err != nil {
			return harness.No(err.Error())
		}
		for _, name := range nodes {
			at := latest[name]
			if at.IsZero() {
				return harness.No("missing active pods on " + name)
			}
			fmt.Println(name, "last pod Ready", at.UTC().Format(time.RFC3339))
		}
		return harness.Yes()
	})
}
