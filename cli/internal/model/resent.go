// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"errors"
	"os"
	"path"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// CredentialFile is the credential a cluster's Alloy writes to the ingest with, in its controllers folder: the Secret
// alloy-ingest with a username and a password.
const CredentialFile = "alloy/alloy-ingest.sops.yaml"

// SecretValues is a Kubernetes Secret's values: a key is under stringData, or under data in base64.
type SecretValues struct {
	StringData map[string]string `yaml:"stringData"`
	Data       map[string]string `yaml:"data"`
}

// Value is the key's value as the file has it; Kubernetes takes stringData over data, empty or not.
func (s SecretValues) Value(key string) string {
	if v, there := s.StringData[key]; there {
		return v
	}
	return s.Data[key]
}

// Resent are the credentials that a new address of the ingest will be sent; the zero value is none.
type Resent struct {
	Address string
	// Files are relative to the project's root.
	Files []string
}

// ClusterCredential is the cluster's credential file, relative to the project's root.
func ClusterCredential(cluster string) string {
	return path.Join("kubernetes", cluster, "controllers", CredentialFile)
}

// ResentTo are the credentials the project has, for an ingest whose address is new.
func (p *Project) ResentTo(ingest project.Ingest, address string) (Resent, error) {
	entries, err := topology.EntryFiles(p.root)
	if err != nil {
		return Resent{}, err
	}
	var all []string
	for _, e := range entries {
		if e.Cluster != ingest.Cluster {
			all = append(all, ClusterCredential(e.Cluster))
		}
	}
	var files []string
	for _, rel := range append(all, project.HostsSecrets) {
		lacks, err := LacksPassword(p.root, rel)
		if err != nil {
			return Resent{}, err
		}
		if !lacks {
			files = append(files, rel)
		}
	}
	if len(files) == 0 {
		return Resent{}, nil
	}
	return Resent{Address: address, Files: files}, nil
}

// LacksPassword says whether the hosts' secrets, or a cluster's credential file, state no password. It decrypts nothing.
func LacksPassword(root, rel string) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	if rel == project.HostsSecrets {
		return project.LacksHostsPassword(raw)
	}
	var secret SecretValues
	if err := secrets.OneDocument(rel, raw, &secret); err != nil {
		return false, err
	}
	return secret.Value("password") == "", nil
}
