// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package access

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// OIDCKubeconfig writes a kubeconfig that signs in through the OpenID Connect provider of talos/oidc.yaml, with kubelogin, to
// autark8s/<project-name>/<path-hash>/<cluster>/kubeconfig-oidc under configHome, and returns its path. It holds no secret.
func OIDCKubeconfig(root string, c topology.Cluster, configHome string) (string, error) {
	cluster := c.Name
	caFile := CAFile(cluster)
	ca, err := os.ReadFile(filepath.Join(root, caFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("no CA certificate for %s: %s (`autark8s cluster sync %s` writes it)", cluster, caFile, cluster)
	} else if err != nil {
		return "", err
	}
	var provider struct {
		Issuer string `yaml:"issuer_url"`
		Client string `yaml:"client_id"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "talos", "oidc.yaml"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	file, err := yamledit.Parse(raw)
	if err == nil {
		err = file.Docs()[0].Decode(&provider)
	}
	if err != nil {
		return "", fmt.Errorf("talos/oidc.yaml: %w", err)
	}
	if provider.Issuer == "" || provider.Client == "" {
		return "", errors.New("talos/oidc.yaml names no issuer_url and client_id: the clusters accept no OIDC sign-in")
	}
	user := "oidc-" + cluster
	type object = map[string]any
	out, err := yamledit.Marshal(object{
		"apiVersion": "v1",
		"kind":       "Config",
		"clusters": []object{{"name": cluster, "cluster": object{
			"server":                     "https://" + c.APIHostname + ":6443",
			"certificate-authority-data": base64.StdEncoding.EncodeToString(ca),
		}}},
		"users": []object{{"name": user, "user": object{"exec": object{
			"apiVersion": "client.authentication.k8s.io/v1",
			"command":    "kubectl",
			"args": []string{"oidc-login", "get-token", "--oidc-issuer-url=" + provider.Issuer, "--oidc-client-id=" + provider.Client,
				"--oidc-pkce-method=S256", "--oidc-extra-scope=profile", "--token-cache-storage=keyring"},
			"interactiveMode":    "IfAvailable",
			"provideClusterInfo": false,
		}}}},
		"contexts":        []object{{"name": user, "context": object{"cluster": cluster, "user": user}}},
		"current-context": user,
	})
	if err != nil {
		return "", err
	}
	dir, err := runtimedir.ProjectFolder(filepath.Join(configHome, "autark8s"), root, cluster)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "kubeconfig-oidc")
	return path, atomicfile.Write(path, out, 0o600)
}
