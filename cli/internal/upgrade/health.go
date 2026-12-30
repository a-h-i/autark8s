// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// AnswerLimit is how long each node has to answer; a test shortens it.
var AnswerLimit = 20 * time.Second

// Etcd is whether a control plane's etcd is healthy, or why that could not be read.
type Etcd struct {
	Healthy bool
	Err     error
}

// KubeNode is a node as Kubernetes lists it.
type KubeNode struct {
	Name      string
	Addresses []string
	Ready     bool
	// Kubelet is the version the node's kubelet reports, or empty.
	Kubelet string
}

var (
	errNotServices = errors.New("talosctl's answer is not a list of services")
	errNotNodes    = errors.New("kubectl's answer is not a list of nodes")
)

// EtcdHealth asks every address at once, one time each, for its services, and returns the answers in the addresses' order.
// No error of it repeats what talosctl printed.
func EtcdHealth(ctx context.Context, env tool.Env, talosconfig string, addresses []string) []Etcd {
	answers := make([]Etcd, len(addresses))
	var wait sync.WaitGroup
	for i, address := range addresses {
		wait.Go(func() {
			limited, cancel := context.WithTimeout(ctx, AnswerLimit)
			defer cancel()
			raw, err := env.Output(limited, nil, "talosctl", "--talosconfig", talosconfig, "--nodes", address, "get", "services", "--output", "yaml")
			if err != nil {
				answers[i].Err = unread(limited, "talosctl failed")
				return
			}
			answers[i].Healthy, answers[i].Err = etcdHealthy(raw)
		})
	}
	wait.Wait()
	return answers
}

// Nodes lists the cluster's nodes, with a kubeconfig it fetches into dir. No error of it repeats what a tool printed.
func Nodes(ctx context.Context, env tool.Env, cluster topology.Cluster, dir string) ([]KubeNode, error) {
	limited, cancel := context.WithTimeout(ctx, AnswerLimit)
	defer cancel()
	kubeconfig, err := access.Kubeconfig(limited, env, cluster, dir, access.Once(AnswerLimit))
	if err != nil {
		return nil, unread(limited, "no kubeconfig could be fetched")
	}
	raw, err := env.Output(limited, nil, "kubectl", "--kubeconfig", kubeconfig, "get", "nodes", "--output", "json")
	if err != nil {
		return nil, unread(limited, "kubectl failed")
	}
	return kubeNodes(raw)
}

// unread says why a read under ctx gave nothing: the limit, or else what failed.
func unread(ctx context.Context, failed string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("no answer within %s", Lasting(AnswerLimit))
	}
	return errors.New(failed)
}

// etcdHealthy reads the Service resources `talosctl get services` printed. A service that does not run has none.
func etcdHealthy(raw []byte) (bool, error) {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return false, errNotServices
	}
	healthy := false
	for _, document := range file.Docs() {
		var service struct {
			Metadata struct{ ID string }
			Spec     struct{ Running, Healthy, Unknown *bool }
		}
		err := document.Decode(&service)
		spec := service.Spec
		if err != nil || service.Metadata.ID == "" || spec.Running == nil || spec.Healthy == nil || spec.Unknown == nil {
			return false, errNotServices
		}
		if service.Metadata.ID == "etcd" {
			healthy = *spec.Running && *spec.Healthy && !*spec.Unknown
		}
	}
	return healthy, nil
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
