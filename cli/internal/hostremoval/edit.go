// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"fmt"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// edit is the cluster's file with the change made and the host out of `hosts`; a pool left without nodes goes too. It
// fails unless the result reads back as the change says.
func edit(c Cluster, host string, change Change) ([]byte, error) {
	path := topology.ClusterFile("", c.Name)
	docs, err := yamledit.Decode(c.file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(docs) != 1 || len(docs[0].Content) != 1 {
		return nil, fmt.Errorf("%s: expected one YAML document", path)
	}
	top := docs[0].Content[0]
	want := wanted(c.Topology, host, change)
	pools := yamledit.Deref(yamledit.Get(top, "node_pools"))
	for _, pool := range c.Topology.Pools {
		nodes := yamledit.Deref(yamledit.Get(yamledit.Deref(yamledit.Get(pools, pool)), "nodes"))
		if nodes == nil {
			continue
		}
		for _, m := range change.Moves {
			setHost(yamledit.Deref(yamledit.Get(nodes, m.Name)), m.To)
		}
		had := len(nodes.Content)
		for _, vm := range change.Drops {
			remove(nodes, vm.Name)
		}
		if had > 0 && len(nodes.Content) == 0 {
			remove(pools, pool)
		}
	}
	if err := setHosts(top, host, want.Hosts); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out, err := yamledit.Encode(docs)
	if err != nil {
		return nil, err
	}
	got, err := topology.ParseCluster(path, out)
	if err != nil || !reflect.DeepEqual(got.Nodes, want.Nodes) || !slices.Equal(got.Hosts, want.Hosts) {
		return nil, fmt.Errorf("%s can't be edited: take %s out of it by hand, then run the command again; nothing was changed", path, host)
	}
	return out, nil
}

// wanted is the topology once the change is made.
func wanted(was topology.Cluster, host string, change Change) topology.Cluster {
	hosts := slices.DeleteFunc(slices.Clone(was.Hosts), func(h string) bool { return h == host })
	var nodes []topology.Node
	for _, n := range was.Nodes {
		if slices.Contains(change.Drops, VM{change.Cluster, n.Name}) {
			continue
		}
		for _, m := range change.Moves {
			if m.Name == n.Name {
				n.Host = m.To
			}
		}
		if n.Host != host && !slices.Contains(hosts, n.Host) {
			hosts = append(hosts, n.Host)
		}
		nodes = append(nodes, n)
	}
	was.Hosts, was.Nodes = hosts, nodes
	return was
}

func setHost(node *yaml.Node, host string) {
	if node == nil {
		return
	}
	value := yamledit.Get(node, "host")
	if value == nil {
		value = &yaml.Node{}
		node.Content = append(node.Content, scalar("host"), value)
	}
	value.Kind, value.Tag, value.Value, value.Alias, value.Style = yaml.ScalarNode, "!!str", host, nil, 0
}

// setHosts takes host out of the list `hosts` and adds those of want it lacks.
func setHosts(top *yaml.Node, host string, want []string) error {
	list, err := yamledit.EnsureSeq(top, "hosts")
	if err != nil {
		return err
	}
	list.Content = slices.DeleteFunc(list.Content, func(n *yaml.Node) bool { return n.Value == host })
	for _, h := range want {
		if !slices.ContainsFunc(list.Content, func(n *yaml.Node) bool { return n.Value == h }) {
			list.Content = append(list.Content, scalar(h))
		}
	}
	return nil
}

func scalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func remove(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = slices.Delete(m.Content, i, i+2)
			return
		}
	}
}
