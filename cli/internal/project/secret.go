// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// NewSecret is a secrets file to make with empty values: Keys at the top of the file, or, with Secret, a Kubernetes
// Secret's stringData.
type NewSecret struct {
	// Rel is the file's path relative to the project's root.
	Rel  string
	Keys []string
	// Secret is the Kubernetes Secret's namespace/name; Type its type, Opaque when empty.
	Secret, Type string
}

var (
	keyName    = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	secretName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?/[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
)

// Write encrypts the file by its rule in .sops.yaml and writes it, refusing one that exists. It returns the file's path.
func (s NewSecret) Write(ctx context.Context, env tool.Env) (string, error) {
	root := env.Root()
	rel := path.Clean(filepath.ToSlash(s.Rel))
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("give the path relative to the project's root: %s", s.Rel)
	}
	if !strings.HasSuffix(rel, ".sops.yaml") && !strings.HasSuffix(rel, ".sops.yml") {
		return "", fmt.Errorf("%s: the name must end in .sops.yaml", rel)
	}
	file := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(file); err == nil {
		return "", fmt.Errorf("%s exists; change it with: sops edit %s", rel, rel)
	}
	if err := s.checkPlace(root, rel); err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for _, k := range s.Keys {
		if !keyName.MatchString(k) {
			return "", fmt.Errorf("not a key name: %s", k)
		}
		if seen[k] {
			return "", fmt.Errorf("%s is given twice", k)
		}
		seen[k] = true
	}
	plain, err := yaml.Marshal(s.document())
	if err != nil {
		return "", err
	}
	encrypted, err := secrets.Encrypt(ctx, env, rel, plain)
	if err != nil && strings.Contains(err.Error(), "no matching creation rules") {
		return "", fmt.Errorf("%w: no rule in %s matches %s", err, SOPSFile, rel)
	}
	if err != nil {
		return "", err
	}
	return file, writeNew(file, encrypted)
}

// checkPlace refuses a file under kubernetes/ outside a cluster's own folder, or one there that is not a Secret, and
// Secret's flags elsewhere.
func (s NewSecret) checkPlace(root, rel string) error {
	under, ok := strings.CutPrefix(rel, "kubernetes/")
	if !ok {
		if s.Secret != "" || s.Type != "" {
			return fmt.Errorf("--k8s-secret and --type are for files under kubernetes/")
		}
		return nil
	}
	cluster, _, _ := strings.Cut(under, "/")
	if _, err := os.Stat(topology.ClusterFile(root, cluster)); err != nil {
		return fmt.Errorf("%s: no cluster's key applies there; put it in a cluster's own folder", rel)
	}
	if err := topology.RefusedName(root, topology.ClusterKind, cluster); err != nil {
		return err
	}
	if !secretName.MatchString(s.Secret) {
		return fmt.Errorf("under kubernetes/ the file is a Secret: add --k8s-secret <namespace>/<name>")
	}
	return nil
}

// document is the file's content: each key with an empty value.
func (s NewSecret) document() *yaml.Node {
	keys := skeleton(s.Keys)
	if s.Secret == "" {
		return keys
	}
	namespace, name, _ := strings.Cut(s.Secret, "/")
	typ := s.Type
	if typ == "" {
		typ = "Opaque"
	}
	doc := mapping("apiVersion", "v1", "kind", "Secret", "metadata")
	doc.Content = append(doc.Content, mapping("name", name, "namespace", namespace))
	doc.Content = append(doc.Content, mapping("type", typ, "stringData").Content...)
	doc.Content = append(doc.Content, keys)
	return doc
}
