// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package access mints short-lived credentials for a cluster's Talos and Kubernetes APIs.
package access

import (
	"context"
	stdx509 "crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/wait"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
	"github.com/siderolabs/crypto/x509"
)

// AdminRole is the Talos role that may do everything.
const AdminRole = "os:admin"

// TalosRoles are the roles Talos knows; it ignores any other in a certificate.
var TalosRoles = []string{
	AdminRole, "os:operator", "os:reader", "os:etcd:backup", "os:image:verifier", "os:meta:writer",
	"os:content-library:reader", "os:content-library:writer", "os:impersonator",
}

// clockSkew is how far a node's clock may be behind this machine's.
const clockSkew = time.Minute

// Certificate is a Talos client certificate, in PEM, with its key and the CA that signed it.
type Certificate struct {
	CA, Cert, Key []byte
	// limited ends the name of a talosconfig with other roles than the admin's.
	limited string
}

// roles reads a comma-separated list of Talos roles.
func roles(list string) ([]string, error) {
	var found []string
	for role := range strings.SplitSeq(list, ",") {
		role = strings.TrimSpace(role)
		if !slices.Contains(TalosRoles, role) {
			return nil, fmt.Errorf("unknown Talos role %q: give one or more of %s, separated by commas", role, strings.Join(TalosRoles, ", "))
		}
		found = append(found, role)
	}
	return found, nil
}

// Mint signs a client certificate with the cluster's OS CA, in memory. role is one Talos role, or several separated by commas.
func Mint(ctx context.Context, env tool.Env, cluster, role string, hours int) (Certificate, error) {
	granted, err := roles(role)
	if err != nil {
		return Certificate{}, err
	}
	bundle := bundleFile(cluster)
	if _, err := os.Stat(filepath.Join(env.Root(), bundle)); errors.Is(err, os.ErrNotExist) {
		return Certificate{}, fmt.Errorf("no Talos secrets for %s: %s", cluster, bundle)
	}
	var pair x509.PEMEncodedCertificateAndKey
	if pair.Crt, err = bundleValue(ctx, env, bundle, "certs", "os", "crt"); err != nil {
		return Certificate{}, err
	}
	if pair.Key, err = bundleValue(ctx, env, bundle, "certs", "os", "key"); err != nil {
		return Certificate{}, err
	}
	ca, err := x509.NewCertificateAuthorityFromCertificateAndKey(&pair)
	if err != nil {
		return Certificate{}, fmt.Errorf("read the Talos CA in %s: %w", bundle, err)
	}
	now := time.Now()
	client, err := x509.NewKeyPair(ca,
		x509.Organization(granted...),
		x509.NotBefore(now.Add(-clockSkew)),
		x509.NotAfter(now.Add(time.Duration(hours)*time.Hour)),
		x509.KeyUsage(stdx509.KeyUsageDigitalSignature),
		x509.ExtKeyUsage([]stdx509.ExtKeyUsage{stdx509.ExtKeyUsageClientAuth}),
	)
	if err != nil {
		return Certificate{}, fmt.Errorf("make the Talos client certificate: %w", err)
	}
	signed := x509.NewCertificateAndKeyFromKeyPair(client)
	return Certificate{CA: pair.Crt, Cert: signed.Crt, Key: signed.Key, limited: fileEnding(granted)}, nil
}

// fileEnding is what the name of a talosconfig with these roles ends with: nothing for the admin's.
func fileEnding(roles []string) string {
	if slices.Equal(roles, []string{AdminRole}) {
		return ""
	}
	// A ":" would split the path where a tool takes a list of them.
	return "-" + strings.NewReplacer("os:", "", ":", "-").Replace(strings.Join(roles, "+"))
}

// JSON is the certificate as the OpenTofu modules take it.
func (c Certificate) JSON() (string, error) {
	out, err := json.Marshal(map[string][]byte{"ca_certificate": c.CA, "client_certificate": c.Cert, "client_key": c.Key})
	return string(out), err
}

// Talosconfig writes a talosconfig with the certificate in dir, for the cluster's API name and its first control plane, and
// returns its path.
func (c Certificate) Talosconfig(cluster topology.Cluster, dir string) (string, error) {
	node, err := cluster.FirstControlPlane()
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
	out, err := yamledit.Marshal(struct {
		Context  string                    `yaml:"context"`
		Contexts map[string]clusterContext `yaml:"contexts"`
	}{cluster.Name, map[string]clusterContext{cluster.Name: {[]string{cluster.APIHostname}, []string{cluster.Address(node)}, encode(c.CA), encode(c.Cert), encode(c.Key)}}})
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "talosconfig"+c.limited)
	return path, atomicfile.Write(path, out, 0o600)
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

func (w Wait) fetch(ctx context.Context, cluster string, ask func(context.Context) error) error {
	tries := 0
	read := func() (bool, error) {
		tries++
		err := w.try(ctx, ask)
		if err == nil {
			return true, nil
		}
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		if tries >= w.Tries {
			return true, fmt.Errorf("no kubeconfig for %s from the API proxy, asked %d times: %w", cluster, tries, err)
		}
		if tries == 1 {
			fmt.Fprintf(w.Log, "waiting for the API proxy of %s: %v\n", cluster, err)
		}
		return false, nil
	}
	if w.Tries <= 1 {
		_, err := read()
		return err
	}
	return wait.Until(ctx, w.Every, read)
}

// Kubeconfig fetches an admin kubeconfig from the cluster into dir, and returns its path.
func Kubeconfig(ctx context.Context, env tool.Env, cluster topology.Cluster, dir string, w Wait) (string, error) {
	certificate, err := Mint(ctx, env, cluster.Name, AdminRole, 1)
	if err != nil {
		return "", err
	}
	work, remove, err := runtimedir.Private(ctx, env, cluster.Name)
	if err != nil {
		return "", err
	}
	defer remove()
	talosconfig, err := certificate.Talosconfig(cluster, work)
	if err != nil {
		return "", err
	}
	fetched := filepath.Join(work, "kubeconfig")
	// The control plane that takes the connection answers for itself, so no other one has to be up.
	ask := func(ctx context.Context) error {
		_, err := env.Output(ctx, nil, "talosctl", "--talosconfig", talosconfig, "kubeconfig", "--nodes", "127.0.0.1", "--force", "--merge=false", fetched)
		return err
	}
	if err := w.fetch(ctx, cluster.Name, ask); err != nil {
		return "", err
	}
	content, err := os.ReadFile(fetched)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "kubeconfig")
	return path, atomicfile.Write(path, content, 0o600)
}
