// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// SOPSFile is the name of the file that says who can decrypt what.
const SOPSFile = ".sops.yaml"

//go:embed sops.yaml.tmpl
var sopsTemplate string

// recipient is an admin's or a cluster's age key; kind is admin or cluster.
type recipient struct{ kind, Name, Key string }

var anchorName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Anchor is the recipient's YAML anchor. A name with a character an anchor can't hold is written in hex, after admin_ or cluster_, which no other name gets.
func (r recipient) Anchor() string {
	if anchorName.MatchString(r.Name) {
		return r.kind + "-" + r.Name
	}
	return r.kind + "_" + hex.EncodeToString([]byte(r.Name))
}

// Comment is the name when the anchor doesn't show it.
func (r recipient) Comment() string {
	if anchorName.MatchString(r.Name) {
		return ""
	}
	return r.Name
}

// Quoted is the name as a YAML key, and on one line of a comment.
func (r recipient) Quoted() string {
	if anchorName.MatchString(r.Name) {
		return r.Name
	}
	return strconv.Quote(r.Name)
}

// PathRegex matches the secrets of the cluster of this name, as YAML text.
func (r recipient) PathRegex() string {
	path := `kubernetes/` + regexp.QuoteMeta(r.Name) + `/.*\.sops\.ya?ml$`
	if anchorName.MatchString(r.Name) {
		return path
	}
	return strconv.Quote(path)
}

// sopsConfig returns the SOPS configuration the keys give: a rule per cluster that has an age key, and one for what
// only admins read.
func sopsConfig(keys Keys) ([]byte, error) {
	var admins, clusters []recipient
	for name, a := range keys.Admins {
		if a.AgeKey != "" {
			admins = append(admins, recipient{"admin", name, a.AgeKey})
		}
	}
	if len(admins) == 0 {
		return nil, fmt.Errorf("no admin has an age key in %s: add one with `autark8s admin add --age`", File)
	}
	for name, c := range keys.Clusters {
		if c.AgeKey != "" {
			clusters = append(clusters, recipient{"cluster", name, c.AgeKey})
		}
	}
	sort.Slice(admins, func(i, j int) bool { return admins[i].Name < admins[j].Name })
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].Name < clusters[j].Name })
	var out bytes.Buffer
	err := template.Must(template.New(SOPSFile).Parse(sopsTemplate)).Execute(&out, struct{ Admins, Clusters []recipient }{admins, clusters})
	return out.Bytes(), err
}

// RenderSOPS writes the SOPS configuration of the project at root from the keys in its project file, and says whether it changed.
func RenderSOPS(root string, keys Keys) (bool, error) {
	want, err := sopsConfig(keys)
	if err != nil {
		return false, err
	}
	path := filepath.Join(root, SOPSFile)
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
		return false, nil
	}
	if err := os.WriteFile(path, want, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// SecretsSync is what SyncSecrets did.
type SecretsSync struct {
	// ConfigChanged says the SOPS configuration was rewritten.
	ConfigChanged bool
	// ReEncrypted are the secrets files that got their rule's recipients, and Failed those that could not, relative to the root.
	ReEncrypted []string
	Failed      []secrets.Failure
}

// Nothing says everything was in line already.
func (s SecretsSync) Nothing() bool {
	return !s.ConfigChanged && len(s.ReEncrypted) == 0 && len(s.Failed) == 0
}

// SyncSecrets writes the SOPS configuration of the project from the keys in its project file, and re-encrypts every secret
// whose recipients are not its rule's. It finishes what an interrupted run left.
func SyncSecrets(ctx context.Context, env tool.Env, keys Keys) (SecretsSync, error) {
	var s SecretsSync
	var err error
	if s.ConfigChanged, err = RenderSOPS(env.Root(), keys); err != nil {
		return s, err
	}
	s.ReEncrypted, s.Failed, err = secrets.ReEncrypt(ctx, env)
	return s, err
}

// CheckSecrets returns what keeps the secrets of the project from what the keys in its project file say, one line per
// problem, with its fix: a SOPS configuration that is not current, or a secret whose recipients are not its rule's.
func CheckSecrets(ctx context.Context, env tool.Env, keys Keys) ([]string, error) {
	current, err := SOPSIsCurrent(env.Root(), keys)
	if err != nil {
		return nil, err
	}
	if !current {
		return []string{fmt.Sprintf("%s is not what %s gives: run `autark8s secret sync`", SOPSFile, File)}, nil
	}
	drifts, err := secrets.Drifts(ctx, env)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, d := range drifts {
		if d.Err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", d.Path, d.Err))
		}
		if len(d.Extra) > 0 {
			problems = append(problems, fmt.Sprintf("%s: still encrypted to %s: run `autark8s secret sync`", d.Path, strings.Join(d.Extra, ", ")))
		}
		if len(d.Missing) > 0 {
			problems = append(problems, fmt.Sprintf("%s: not encrypted to %s: run `autark8s secret sync`", d.Path, strings.Join(d.Missing, ", ")))
		}
	}
	return problems, nil
}

// SOPSIsCurrent says whether the SOPS configuration of the project at root is what the keys in its project file give.
func SOPSIsCurrent(root string, keys Keys) (bool, error) {
	want, err := sopsConfig(keys)
	if err != nil {
		return false, err
	}
	have, err := os.ReadFile(filepath.Join(root, SOPSFile))
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return bytes.Equal(have, want), nil
}
