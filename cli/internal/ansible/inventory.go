// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

type object = map[string]any

// Inventory is the inventory of all the project's hosts for a run on the selected ones, or nil when the person gives their own in
// ANSIBLE_INVENTORY.
func Inventory(env tool.Env, p *model.Project, selected []string) ([]byte, error) {
	if env.Get("ANSIBLE_INVENTORY") != "" {
		return nil, nil
	}
	raw, err := inventory(p, selected)
	if err != nil {
		return nil, fmt.Errorf("inventory: %w", err)
	}
	return raw, nil
}

func inventory(p *model.Project, selected []string) ([]byte, error) {
	names, err := p.Hosts()
	if err != nil {
		return nil, err
	}
	if err := checkNames(names, selected); err != nil {
		return nil, err
	}
	topo, err := p.Topology()
	if err != nil {
		return nil, err
	}
	file, err := p.Settings()
	if err != nil {
		return nil, err
	}
	settings, err := file.ForHosts()
	if err != nil {
		return nil, err
	}
	resolvers := settings.Resolvers
	if resolvers == nil {
		resolvers = []string{"9.9.9.9", "149.112.112.112"}
	}
	members := object{}
	for name, h := range topo.Hosts {
		members[name] = hostVars(h, list(resolvers), settings.IngestAddress)
	}
	for _, c := range topo.Clusters {
		if err := addCluster(members, c, topo.VSwitches); err != nil {
			return nil, fmt.Errorf("topology/clusters/%s.yaml: %w", c.Name, err)
		}
	}
	vars := object{"admin_ssh_keys": list(settings.SSHKeys), "trust_roots_pem": settings.TrustRoots}
	node, err := inventoryNode(object{"hosts": object{"hosts": members, "vars": vars}})
	if err != nil {
		return nil, err
	}
	// Ansible templates none of the strings below !unsafe; on a string itself the tag would drop its quotes.
	node.Tag = "!unsafe"
	return yamledit.Marshal(node)
}

// checkNames refuses a host whose name means something else to Ansible, and a selected host without a file.
func checkNames(hosts, selected []string) error {
	for _, name := range project.AnsibleGroups {
		if slices.Contains(hosts, name) {
			return fmt.Errorf("topology/hosts/%s.yaml: host %q conflicts with an Ansible group and can change target selection; rename the host and update its references", name, name)
		}
	}
	if slices.Contains(hosts, project.AnsibleWorkstation) {
		return errors.New("topology/hosts/localhost.yaml: host \"localhost\" is Ansible's name for the workstation, whose own tasks would run on this host; rename the host and update its references")
	}
	for _, name := range selected {
		if !slices.Contains(hosts, name) {
			return topology.NoHostFile(name)
		}
	}
	return nil
}

func list(texts []string) []any {
	items := make([]any, len(texts))
	for i, text := range texts {
		items[i] = text
	}
	return items
}

// inventoryNode quotes string keys and values for Ansible's YAML 1.1 reader.
func inventoryNode(value any) (*yaml.Node, error) {
	node := new(yaml.Node)
	switch v := value.(type) {
	case object:
		node.Kind = yaml.MappingNode
		for _, key := range slices.Sorted(maps.Keys(v)) {
			child, err := inventoryNode(v[key])
			if err != nil {
				return nil, err
			}
			node.Content = append(node.Content, quoted(key), child)
		}
	case []any:
		node.Kind = yaml.SequenceNode
		for _, item := range v {
			child, err := inventoryNode(item)
			if err != nil {
				return nil, err
			}
			node.Content = append(node.Content, child)
		}
	case string:
		return quoted(v), nil
	case float64:
		node.Kind = yaml.ScalarNode
		node.Tag = "!!float"
		node.Value = strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(node.Value, ".") {
			node.Tag = "!!int"
		}
	default:
		if err := node.Encode(value); err != nil {
			return nil, err
		}
	}
	return node, nil
}

func quoted(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: value}
}

func hostVars(h object, defaults []any, ingest string) object {
	hardware := h["hardware"].(object)
	uplink, _ := hardware["uplink"].(object)
	drives, _ := hardware["drives"].([]any)
	ids := make([]any, 0, len(drives))
	for _, drive := range drives {
		ids = append(ids, drive.(object)["id"])
	}
	storage, ok := h["storage"].(object)
	if !ok {
		storage = object{}
	}
	if dns, ok := h["dns"].(object); ok {
		defaults = []any{dns["primary"], dns["secondary"]}
	}
	return object{
		"ansible_host": h["address"], "provider_id": h["provider_id"],
		"storage": storage, "hardware_drives": ids, "uplink_mac": uplink["mac"],
		"resolvers_servers": defaults, "clusters": []any{},
		// A host's own variable, which none of the project's group_vars override.
		"alloy_ingest_url": ingest,
	}
}

// clusterVLAN is the VLAN of the vSwitch the cluster is on, or nil when it is on none.
func clusterVLAN(cluster string, switches []topology.VSwitch) (any, error) {
	for _, v := range switches {
		if !v.Clusters[cluster] {
			continue
		}
		if v.VLAN == 0 {
			return nil, fmt.Errorf("vswitches/%s.yaml has no vlan", v.Name)
		}
		return v.VLAN, nil
	}
	return nil, nil
}

func addCluster(hosts object, cluster topology.Cluster, switches []topology.VSwitch) error {
	vlan, err := clusterVLAN(cluster.Name, switches)
	if err != nil {
		return err
	}
	bridge := fmt.Sprint("br-local-", cluster.ID)
	if vlan != nil {
		bridge = fmt.Sprint("br-vlan", vlan)
	}
	local := map[string][]any{}
	for _, n := range cluster.Nodes {
		if n.ControlPlane {
			ip := fmt.Sprintf("10.33.%d.%d", cluster.ID, n.IPLastOctet)
			local[n.Host] = append(local[n.Host], object{"name": n.Name, "out_ip": ip})
		}
	}
	for _, h := range cluster.Hosts {
		vars := hosts[h].(object)
		if vars["uplink_mac"] == nil {
			return fmt.Errorf("host %s has clusters but no hardware.uplink.mac: topology/hosts/%s.yaml", h, h)
		}
		cps, peers := local[h], []any{}
		if len(cps) > 0 {
			for _, other := range slices.Sorted(maps.Keys(local)) {
				if other != h {
					peers = append(peers, object{"name": other, "address": hosts[other].(object)["ansible_host"]})
				}
			}
		}
		entry := object{
			"name": cluster.Name, "vlan": vlan, "bridge": bridge, "mtu": 1400,
			"api_hostname": cluster.APIHostname, "controlplanes": cps, "api_peers": peers,
		}
		vars["clusters"] = append(vars["clusters"].([]any), entry)
	}
	return nil
}
