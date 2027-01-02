// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// KubeNode is a node as Kubernetes lists it.
type KubeNode struct {
	Name      string
	Addresses []string
	Ready     bool
	// Kubelet is the version the node's kubelet reports, or empty.
	Kubelet string
}

var errNotNodes = errors.New("kubectl's answer is not a list of nodes")

// Nodes lists the cluster's nodes, with a kubeconfig it fetches into dir. No error of it repeats what a tool printed.
func Nodes(ctx context.Context, env tool.Env, cluster topology.Cluster, dir string) ([]KubeNode, error) {
	limited, cancel := context.WithTimeout(ctx, clusterhealth.AnswerLimit)
	defer cancel()
	kubeconfig, err := access.Kubeconfig(limited, env, cluster, dir, access.Once(clusterhealth.AnswerLimit))
	if err != nil {
		return nil, clusterhealth.Unread(limited, "no kubeconfig could be fetched")
	}
	raw, err := env.Output(limited, nil, "kubectl", "--kubeconfig", kubeconfig, "get", "nodes", "--output", "json")
	if err != nil {
		return nil, clusterhealth.Unread(limited, "kubectl failed")
	}
	return kubeNodes(raw)
}

// kubeNodes reads the list `kubectl get nodes` printed.
func kubeNodes(raw []byte) ([]KubeNode, error) {
	var list struct {
		Items *[]struct {
			Metadata struct{ Name string }
			Status   struct {
				NodeInfo   struct{ KubeletVersion string }
				Addresses  []struct{ Type, Address string }
				Conditions []struct{ Type, Status string }
			}
		}
	}
	if json.Unmarshal(raw, &list) != nil || list.Items == nil {
		return nil, errNotNodes
	}
	if len(*list.Items) == 0 {
		return nil, errors.New("kubectl listed no node")
	}
	var nodes []KubeNode
	for _, item := range *list.Items {
		if item.Metadata.Name == "" {
			return nil, errNotNodes
		}
		node := KubeNode{Name: printable.Text(item.Metadata.Name), Kubelet: printable.Text(item.Status.NodeInfo.KubeletVersion)}
		for _, a := range item.Status.Addresses {
			if a.Type == "InternalIP" {
				node.Addresses = append(node.Addresses, printable.Text(a.Address))
			}
		}
		for _, c := range item.Status.Conditions {
			if c.Type == "Ready" {
				node.Ready = c.Status == "True"
			}
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}
