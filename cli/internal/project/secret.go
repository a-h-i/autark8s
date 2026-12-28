// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// NewSecret is a secrets file to make: its keys at the top of the file, or, with Secret, in a Kubernetes Secret's stringData.
type NewSecret struct {
	// Rel is the file's path relative to the project's root.
	Rel string
	// Keys get an empty value each.
	Keys []string
	// Generate are keys that get a random value each.
	Generate []string
	// Secret is the Kubernetes Secret's namespace/name; Type its type, Opaque when empty.
	Secret, Type string
}

var (
	keyName    = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	secretName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?/[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
)

// Write encrypts the file by its rule in .sops.yaml and writes it, refusing one that exists. It returns the file's path.
func (s NewSecret) Write(ctx context.Context, env tool.Env) (_ string, failed error) {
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
	for _, k := range slices.Concat(s.Keys, s.Generate) {
		if !keyName.MatchString(k) {
			return "", fmt.Errorf("not a key name: %s", k)
		}
		if seen[k] {
			return "", fmt.Errorf("%s is given twice", k)
		}
		seen[k] = true
	}
	document, values, err := s.document()
	if err != nil {
		return "", err
	}
	defer func() { failed = withoutValues(failed, values) }()
	plain, err := yaml.Marshal(document)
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
	if err := s.checkEncrypted(rel, encrypted); err != nil {
		return "", err
	}
	return file, writeNew(file, encrypted)
}

// withoutValues is err with each of values replaced in its text, and err itself when it holds none.
func withoutValues(err error, values []string) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	for _, v := range values {
		text = strings.ReplaceAll(text, v, "[generated value]")
	}
	if text == err.Error() {
		return err
	}
	return errors.New(text)
}

// checkEncrypted refuses a file in which SOPS left a generated value readable.
func (s NewSecret) checkEncrypted(rel string, encrypted []byte) error {
	var doc map[string]any
	if err := yaml.Unmarshal(encrypted, &doc); err != nil {
		return fmt.Errorf("%s: sops did not write YAML", rel)
	}
	if s.Secret != "" {
		doc, _ = doc["stringData"].(map[string]any)
	}
	for _, k := range s.Generate {
		if value, _ := doc[k].(string); !strings.HasPrefix(value, "ENC[") {
			return fmt.Errorf("%s: SOPS would leave %s in plain text, so it can't be generated: give the key another name", rel, k)
		}
	}
	return nil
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
	if !secretName.MatchString(s.Secret) {
		return fmt.Errorf("under kubernetes/ the file is a Secret: add --k8s-secret <namespace>/<name>")
	}
	return nil
}

// document is the file's content, each key of Keys with an empty value, then each of Generate with a random one; and those random ones.
func (s NewSecret) document() (*yaml.Node, []string, error) {
	keys := skeleton(s.Keys)
	var values []string
	for _, k := range s.Generate {
		value, err := secrets.Password()
		if err != nil {
			return nil, nil, err
		}
		values = append(values, value)
		keys.Content = append(keys.Content, mapping(k, value).Content...)
	}
	if s.Secret == "" {
		return keys, values, nil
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
	return doc, values, nil
}
