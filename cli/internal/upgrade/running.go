// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// AnswerLimit is how long each node has to answer; a test shortens it.
var AnswerLimit = 20 * time.Second

// Node is a node to ask which Kubernetes it runs.
type Node struct {
	Address      string
	ControlPlane bool
}

// Answer is the versions a node's machine config names, without the leading v, or why they could not be read.
type Answer struct {
	Versions []string
	Err      error
}

// errNotUnderstood never repeats the answer: a machine config holds the cluster's secrets.
var errNotUnderstood = errors.New("talosctl's answer is not a machine config that names its Kubernetes images")

// Running asks every node at once, one time each, for its machine config, and returns the answers in the nodes' order.
func Running(ctx context.Context, env tool.Env, talosconfig string, nodes []Node) []Answer {
	answers := make([]Answer, len(nodes))
	var wait sync.WaitGroup
	for i, n := range nodes {
		wait.Go(func() {
			limited, cancel := context.WithTimeout(ctx, AnswerLimit)
			defer cancel()
			raw, err := env.Output(limited, nil, "talosctl", "--talosconfig", talosconfig, "--nodes", n.Address, "get", "machineconfig", "v1alpha1", "--output", "yaml")
			if err == nil {
				answers[i].Versions, err = versions(raw, n.ControlPlane)
			}
			answers[i].Err = err
		})
	}
	wait.Wait()
	return answers
}

// versions reads the tags of the Kubernetes images in the machine config that `talosctl get` printed.
func versions(raw []byte, controlPlane bool) ([]string, error) {
	var resource struct{ Spec string }
	if yaml.Unmarshal(raw, &resource) != nil {
		return nil, errNotUnderstood
	}
	wanted := []string{"KubeletConfig"}
	if controlPlane {
		wanted = append(wanted, "KubeAPIServerConfig", "KubeControllerManagerConfig", "KubeSchedulerConfig")
	}
	tags := map[string]string{}
	for documents := yaml.NewDecoder(bytes.NewReader([]byte(resource.Spec))); ; {
		var document struct {
			Kind  string
			Image any
		}
		err := documents.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errNotUnderstood
		}
		if image, ok := document.Image.(string); ok {
			tags[document.Kind] = tag(image)
		}
	}
	var found []string
	for _, kind := range wanted {
		if tags[kind] == "" {
			return nil, errNotUnderstood
		}
		found = append(found, tags[kind])
	}
	return found, nil
}

// tag is an image's tag without the leading v, or "" when it has none.
func tag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	_, t, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	return strings.TrimPrefix(t, "v")
}
