// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

type object = map[string]any

func inventory(root string, selected []string) ([]byte, error) {
	hosts, err := documents(root, "hosts")
	if err != nil {
		return nil, err
	}
	for _, name := range project.AnsibleGroups {
		if hosts[name] != nil {
			return nil, fmt.Errorf("topology/hosts/%s.yaml: host %q conflicts with an Ansible group and can change target selection; rename the host and update its references", name, name)
		}
	}
	if hosts[project.AnsibleWorkstation] != nil {
		return nil, errors.New("topology/hosts/localhost.yaml: host \"localhost\" is Ansible's name for the workstation, whose own tasks would run on this host; rename the host and update its references")
	}
	for _, name := range selected {
		if hosts[name] == nil {
			return nil, topology.NoHostFile(name)
		}
	}
	clusters, err := documents(root, "clusters")
	if err != nil {
		return nil, err
	}
	switches, err := documents(root, "vswitches")
	if err != nil {
		return nil, err
	}
	vars, defaults, ingest, err := groupVars(root)
	if err != nil {
		return nil, err
	}
	members := object{}
	for name, h := range hosts {
		members[name] = hostVars(h, defaults, ingest)
	}
	for _, name := range slices.Sorted(maps.Keys(clusters)) {
		if err := addCluster(members, clusters[name], switches); err != nil {
			return nil, fmt.Errorf("topology/clusters/%s.yaml: %w", name, err)
		}
	}
	node, err := inventoryNode(object{"hosts": object{"hosts": members, "vars": vars}})
	if err != nil {
		return nil, err
	}
	// Ansible templates none of the strings below !unsafe; on a string itself the tag would drop its quotes.
	node.Tag = "!unsafe"
	return yaml.Marshal(node)
}

func documents(root, kind string) (map[string]object, error) {
	docs := map[string]object{}
	dir := filepath.Join("topology", kind)
	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".yaml")
		if !ok {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		file := filepath.Join(root, path)
		info, err := os.Stat(file)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: expected a regular file", path)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		doc, err := topology.Validate(path, raw)
		if err != nil {
			return nil, topology.NameAlone(err)
		}
		docs[name] = doc
	}
	return docs, nil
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

// groupVars are the variables all hosts share, the resolvers of a host that names none, and the address hosts send telemetry to.
func groupVars(root string) (vars object, defaults []any, ingest string, err error) {
	var settings struct {
		Admins yaml.Node
		Trust  struct{ Roots any }
		DNS    struct {
			Default struct {
				Host *struct{ Primary, Secondary string }
			}
			Infra struct{ Zone string }
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, project.File))
	if err != nil {
		return nil, nil, "", err
	}
	if err := yaml.Unmarshal(raw, &settings); err != nil {
		return nil, nil, "", fmt.Errorf("%s: invalid inventory settings%s", project.File, topology.NearLine(err))
	}
	bundle, err := trustroots.Inventory(root, settings.Trust.Roots)
	if err != nil {
		return nil, nil, "", err
	}
	keys, err := adminKeys(settings.Admins)
	if err != nil {
		return nil, nil, "", err
	}
	vars = object{"admin_ssh_keys": keys, "trust_roots_pem": bundle}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil, nil, "", fmt.Errorf("%s: invalid inventory settings%s", project.File, topology.NearLine(err))
	}
	ingest, err = project.HostIngestAddress(file.Docs()[0], settings.DNS.Infra.Zone)
	if err != nil {
		return nil, nil, "", err
	}
	defaults = []any{"9.9.9.9", "149.112.112.112"}
	if pair := settings.DNS.Default.Host; pair != nil {
		if pair.Primary == "" || pair.Secondary == "" {
			return nil, nil, "", fmt.Errorf("%s: dns.default.host needs a primary and a secondary", project.File)
		}
		defaults = []any{pair.Primary, pair.Secondary}
	}
	return vars, defaults, ingest, nil
}

func adminKeys(admins yaml.Node) ([]any, error) {
	keys := []any{}
	if admins.Kind == 0 || admins.Tag == "!!null" {
		return keys, nil
	}
	if admins.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: admins must be a mapping", project.File)
	}
	for i := 0; i < len(admins.Content); i += 2 {
		var admin struct {
			Key any `yaml:"ssh_key"`
		}
		if admins.Content[i+1].Decode(&admin) != nil {
			return nil, fmt.Errorf("%s: invalid admin", project.File)
		}
		if admin.Key == nil {
			continue
		}
		name := admins.Content[i].Value
		key, _ := admin.Key.(string)
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("%s: the ssh_key of admin %q must be one SSH public key", project.File, name)
		}
		keys = append(keys, key+" "+name)
	}
	return keys, nil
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

func clusterVLAN(name string, switches map[string]object) (any, error) {
	var owner string
	for _, sw := range slices.Sorted(maps.Keys(switches)) {
		if _, ok := switches[sw]["clusters"].(object)[name]; !ok {
			continue
		}
		if owner != "" {
			return nil, fmt.Errorf("cluster %s is in more than one vSwitch file: %s.yaml and %s.yaml", name, owner, sw)
		}
		owner = sw
	}
	if owner == "" {
		return nil, nil
	}
	vlan := switches[owner]["vlan"]
	if vlan == nil {
		return nil, fmt.Errorf("vswitches/%s.yaml has no vlan", owner)
	}
	for _, sw := range slices.Sorted(maps.Keys(switches)) {
		if sw != owner && fmt.Sprint(switches[sw]["vlan"]) == fmt.Sprint(vlan) {
			return nil, fmt.Errorf("more than one vSwitch file has the vlan %v: %s.yaml and %s.yaml", vlan, owner, sw)
		}
	}
	return vlan, nil
}

func addCluster(hosts, cluster object, switches map[string]object) error {
	name := cluster["name"].(string)
	vlan, err := clusterVLAN(name, switches)
	if err != nil {
		return err
	}
	bridge := fmt.Sprint("br-local-", cluster["id"])
	if vlan != nil {
		bridge = fmt.Sprint("br-vlan", vlan)
	}
	var members []string
	for _, member := range cluster["hosts"].([]any) {
		h := member.(string)
		if hosts[h] == nil {
			return topology.NoHostFile(h)
		}
		members = append(members, h)
	}
	local := map[string][]any{}
	pools := cluster["node_pools"].(object)

	for _, poolName := range slices.Sorted(maps.Keys(pools)) {
		pool := pools[poolName].(object)
		nodes := pool["nodes"].(object)
		for _, n := range slices.Sorted(maps.Keys(nodes)) {
			node := nodes[n].(object)
			h := node["host"].(string)
			if !slices.Contains(members, h) {
				return fmt.Errorf("node %s: host %s is not listed in hosts", n, h)
			}
			if pool["role"] == "controlplane" {
				ip := fmt.Sprintf("10.33.%v.%v", cluster["id"], node["ip_last_octet"])
				local[h] = append(local[h], object{"name": n, "out_ip": ip})
			}
		}
	}
	cpHosts := slices.Sorted(maps.Keys(local))
	for _, h := range members {
		vars := hosts[h].(object)
		if vars["uplink_mac"] == nil {
			return fmt.Errorf("host %s has clusters but no hardware.uplink.mac: topology/hosts/%s.yaml", h, h)
		}
		cps := local[h]
		slices.SortFunc(cps, func(a, b any) int { return strings.Compare(a.(object)["name"].(string), b.(object)["name"].(string)) })
		peers := []any{}
		if len(cps) > 0 {
			for _, other := range cpHosts {
				if other != h {
					peers = append(peers, object{"name": other, "address": hosts[other].(object)["ansible_host"]})
				}
			}
		}
		entry := object{
			"name": name, "vlan": vlan, "bridge": bridge, "mtu": 1400,
			"api_hostname": cluster["api_hostname"], "controlplanes": cps, "api_peers": peers,
		}
		vars["clusters"] = append(vars["clusters"].([]any), entry)
	}
	return nil
}
