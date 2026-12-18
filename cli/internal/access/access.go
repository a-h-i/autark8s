// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package access mints short-lived credentials for a cluster's Talos and Kubernetes APIs.
package access

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// AdminRole is the Talos role that may do everything.
const AdminRole = "os:admin"

// Certificate is a Talos client certificate, in PEM, with its key and the CA that signed it.
type Certificate struct {
	CA, Cert, Key []byte
}

// Mint signs a client certificate with the cluster's OS CA. The CA's key is on disk only in a private folder, for the run.
func Mint(ctx context.Context, env tool.Env, cluster, role string, hours int) (Certificate, error) {
	bundle := filepath.ToSlash(filepath.Join(topology.TalosDir("", cluster), "secrets.sops.yaml"))
	if _, err := os.Stat(filepath.Join(env.Root(), bundle)); errors.Is(err, os.ErrNotExist) {
		return Certificate{}, fmt.Errorf("no Talos secrets for %s: %s", cluster, bundle)
	}
	work, remove, err := runtimedir.Private(ctx, env, cluster)
	if err != nil {
		return Certificate{}, err
	}
	defer remove()
	for _, half := range []string{"crt", "key"} {
		encoded, err := secrets.Value(ctx, env, bundle, "certs", "os", half)
		if err != nil {
			return Certificate{}, err
		}
		pem, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
		if err != nil {
			return Certificate{}, fmt.Errorf("certs.os.%s in %s is not base64", half, bundle)
		}
		if err := os.WriteFile(filepath.Join(work, "os."+half), pem, 0o600); err != nil {
			return Certificate{}, err
		}
	}
	for _, args := range [][]string{
		{"gen", "key", "--name", "client"},
		{"gen", "csr", "--key", "client.key", "--ip", "127.0.0.1", "--roles", role},
		{"gen", "crt", "--ca", "os", "--csr", "client.csr", "--name", "client", "--hours", strconv.Itoa(hours)},
	} {
		if _, err := env.In(work).Output(ctx, nil, "talosctl", args...); err != nil {
			return Certificate{}, fmt.Errorf("make the Talos client certificate: %w", err)
		}
	}
	var c Certificate
	for name, half := range map[string]*[]byte{"os.crt": &c.CA, "client.crt": &c.Cert, "client.key": &c.Key} {
		if *half, err = os.ReadFile(filepath.Join(work, name)); err != nil {
			return Certificate{}, err
		}
	}
	return c, nil
}

// JSON is the certificate as the OpenTofu modules take it.
func (c Certificate) JSON() (string, error) {
	out, err := json.Marshal(map[string][]byte{"ca_certificate": c.CA, "client_certificate": c.Cert, "client_key": c.Key})
	return string(out), err
}

// Talosconfig writes a talosconfig with the certificate in dir, for the cluster's API name and its first control plane, and
// returns its path.
func (c Certificate) Talosconfig(root, cluster, dir string) (string, error) {
	t, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return "", err
	}
	node, err := t.FirstControlPlane()
	if err != nil {
		return "", err
	}
	type clusterContext struct {
		Endpoints []string `yaml:"endpoints"`
		Nodes     []string `yaml:"nodes"`
		CA        string   `yaml:"ca"`
		Cert      string   `yaml:"crt"`
		Key       string   `yaml:"key"`
	}
	encode := base64.StdEncoding.EncodeToString
	out, err := yaml.Marshal(struct {
		Context  string                    `yaml:"context"`
		Contexts map[string]clusterContext `yaml:"contexts"`
	}{cluster, map[string]clusterContext{cluster: {[]string{t.APIHostname}, []string{t.Address(node)}, encode(c.CA), encode(c.Cert), encode(c.Key)}}})
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "talosconfig")
	return path, replace(path, out)
}

// Wait is how often to ask an API that doesn't answer, and where to say that it doesn't.
type Wait struct {
	Tries int
	Every time.Duration
	// Limit ends a try that takes longer; zero is no limit.
	Limit time.Duration
	Log   io.Writer
}

// APIProxy waits five minutes, for a cluster whose API is still coming up.
func APIProxy(log io.Writer) Wait { return Wait{Tries: 60, Every: 5 * time.Second, Log: log} }

// Once asks one time, for a cluster that should be up.
func Once(limit time.Duration) Wait { return Wait{Tries: 1, Limit: limit, Log: io.Discard} }

func (w Wait) try(ctx context.Context, ask func(context.Context) error) error {
	if w.Limit > 0 {
		limited, cancel := context.WithTimeout(ctx, w.Limit)
		defer cancel()
		ctx = limited
	}
	return ask(ctx)
}

// Kubeconfig fetches an admin kubeconfig from the cluster into dir, and returns its path.
func Kubeconfig(ctx context.Context, env tool.Env, cluster, dir string, wait Wait) (string, error) {
	certificate, err := Mint(ctx, env, cluster, AdminRole, 1)
	if err != nil {
		return "", err
	}
	work, remove, err := runtimedir.Private(ctx, env, cluster)
	if err != nil {
		return "", err
	}
	defer remove()
	talosconfig, err := certificate.Talosconfig(env.Root(), cluster, work)
	if err != nil {
		return "", err
	}
	fetched := filepath.Join(work, "kubeconfig")
	for try := 1; ; try++ {
		err := wait.try(ctx, func(ctx context.Context) error {
			_, err := env.Output(ctx, nil, "talosctl", "--talosconfig", talosconfig, "kubeconfig", "--force", "--merge=false", fetched)
			return err
		})
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if try >= wait.Tries {
			return "", fmt.Errorf("no kubeconfig for %s from the API proxy, asked %d times: %w", cluster, try, err)
		}
		if try == 1 {
			fmt.Fprintf(wait.Log, "waiting for the API proxy of %s: %v\n", cluster, err)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(wait.Every):
		}
	}
	content, err := os.ReadFile(fetched)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "kubeconfig")
	return path, replace(path, content)
}

// replace writes content to path for its owner alone, in one step.
func replace(path string, content []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new.")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
