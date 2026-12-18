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
	bundle := filepath.ToSlash(filepath.Join(topology.TalosDir("", cluster), "secrets.sops.yaml"))
	if _, err := os.Stat(filepath.Join(env.Root(), bundle)); err != nil {
		return nil, fmt.Errorf("read the Kubernetes CA from %s: %w", bundle, err)
	}
	encoded, err := secrets.Value(ctx, env, bundle, "certs", "k8s", "crt")
	if err != nil {
		return nil, err
	}
	ca, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		return nil, fmt.Errorf("certs.k8s.crt in %s is not base64", bundle)
	}
	return ca, nil
}
