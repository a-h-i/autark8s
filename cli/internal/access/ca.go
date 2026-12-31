// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package access

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// CAFile is the cluster's Kubernetes CA certificate, relative to the project's root.
func CAFile(cluster string) string {
	return filepath.ToSlash(filepath.Join(topology.TalosDir("", cluster), "kubernetes-ca.crt"))
}

// KubernetesCA returns the cluster's Kubernetes CA certificate, in PEM, from its Talos secrets bundle. Only the
// certificate is decrypted, never its key.
func KubernetesCA(ctx context.Context, env tool.Env, cluster string) ([]byte, error) {
	bundle := bundleFile(cluster)
	if _, err := os.Stat(filepath.Join(env.Root(), bundle)); err != nil {
		return nil, fmt.Errorf("read the Kubernetes CA from %s: %w", bundle, err)
	}
	return bundleValue(ctx, env, bundle, "certs", "k8s", "crt")
}

// bundleFile is the cluster's encrypted Talos secrets bundle, relative to the project's root.
func bundleFile(cluster string) string {
	return filepath.ToSlash(filepath.Join(topology.TalosDir("", cluster), "secrets.sops.yaml"))
}

// bundleValue decrypts the value at the path of keys in the bundle, which holds it in base64: a certificate or a key in PEM, or a raw key.
func bundleValue(ctx context.Context, env tool.Env, bundle string, key ...string) ([]byte, error) {
	encoded, err := secrets.Value(ctx, env, bundle, key...)
	if err != nil {
		return nil, err
	}
	value, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		return nil, fmt.Errorf("%s in %s is not base64", strings.Join(key, "."), bundle)
	}
	return value, nil
}

// EncryptionKey is the key the cluster's API server encrypts Secrets with in etcd, from its Talos secrets bundle.
func EncryptionKey(ctx context.Context, env tool.Env, cluster string) (*[32]byte, error) {
	const group, name = "secrets", "secretboxencryptionsecret"
	bundle := bundleFile(cluster)
	raw, err := os.ReadFile(filepath.Join(env.Root(), bundle))
	if err != nil {
		return nil, fmt.Errorf("read the encryption key of %s: %w", cluster, err)
	}
	var names struct {
		Secrets map[string]any `yaml:"secrets"`
	}
	if err := secrets.OneDocument(bundle, raw, &names); err != nil {
		return nil, err
	}
	if names.Secrets[name] == nil {
		return nil, fmt.Errorf("%s has no %s.%s, so no snapshot can be checked against it", bundle, group, name)
	}
	key, err := bundleValue(ctx, env, bundle, group, name)
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("%s.%s in %s is not a key of 32 bytes", group, name, bundle)
	}
	return (*[32]byte)(key), nil
}
