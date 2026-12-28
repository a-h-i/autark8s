// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// hosts_ingest.go holds the v0.3.0 steps that leave a project no address of the hosts' own beside observability.ingest.

package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// hostsIngestHeader says in the header of autark8s.yaml that a host's Alloy follows the ingest too.
var hostsIngestHeader = RenameText{Path: projectFile, Pairs: [][2]string{{
	"`autark8s observability set` sets it. Unset, no cluster runs Alloy.\n",
	"`autark8s observability set` sets it. Unset, no cluster runs Alloy, and each host's is off.\n",
}}}

const (
	hostsSecretsFile = "ansible/inventory/group_vars/hosts.sops.yaml"
	hostsAddressKey  = "alloy_ingest_url_unencrypted"
	// sopsNoKey is sops' exit code when no key it has opens the file.
	sopsNoKey = 128
)

// HostsAddress takes the hosts' own ingest address out of their secrets file with the project's sops, which needs the age key
// of one of the file's recipients and keeps every other value and the recipients. It stops while sops can't, and while any
// other file git tracks uses the key, which is the person's to resolve.
type HostsAddress struct{}

// Apply removes the key and returns the secrets file when it had it, or when an earlier run that was cut off changed it.
func (HostsAddress) Apply(env Env) ([]string, error) {
	had, err := hasHostsAddress(env.Root)
	if err != nil {
		return nil, err
	}
	// Status, unlike a diff with HEAD, also works in a repository without a commit.
	changed, err := gitFiles(env.Root, "status", "--porcelain", "--untracked-files=no", "--", hostsSecretsFile)
	if err != nil {
		return nil, err
	}
	if had || len(changed) > 0 {
		changed = []string{hostsSecretsFile}
	}
	var stop Stop
	if had {
		args := []string{"unset", hostsSecretsFile, `["` + hostsAddressKey + `"]`}
		runErr := env.Run(env.Root, "mise", append([]string{"exec", "sops", "--", "sops"}, args...)...)
		left, err := hasHostsAddress(env.Root)
		if err != nil {
			return changed, err
		}
		if runErr != nil || left {
			why := "sops' own message is above. Settle what it names; going on tries again"
			var exit *exec.ExitError
			if errors.As(runErr, &exit) && exit.ExitCode() == sopsNoKey {
				why = fmt.Sprintf("Going on tries again: it needs the age key of one of the file's recipients. By hand: `mise exec sops -- sops %s %s '%s'`", args[0], args[1], args[2])
			}
			stop.Files = append(stop.Files, Unsettled{File: hostsSecretsFile, Why: fmt.Sprintf("sops could not take out %s, which has no effect any more. %s", hostsAddressKey, why)})
		}
	}
	others, err := usesOfHostsAddress(env.Root)
	if err != nil {
		return changed, err
	}
	for _, u := range others {
		if u.File != hostsSecretsFile || len(stop.Files) == 0 {
			stop.Files = append(stop.Files, u)
		}
	}
	if len(stop.Files) > 0 {
		return changed, &stop
	}
	return changed, nil
}

// Continue looks again, once the person has resolved what the stop named.
func (s HostsAddress) Continue(env Env) ([]string, error) { return s.Apply(env) }

// hasHostsAddress says whether the hosts' secrets file sets the key.
func hasHostsAddress(root string) (bool, error) {
	docs, err := yamledit.Read(filepath.Join(root, hostsSecretsFile))
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return len(docs) > 0 && len(docs[0].Content) > 0 && yamledit.Key(docs[0].Content[0], hostsAddressKey) != nil, nil
}

var (
	hostsAddressWord = regexp.MustCompile(`\b` + hostsAddressKey + `\b`)
	// collectionFolder is the folder of an installed Ansible collection that a file is in.
	collectionFolder = regexp.MustCompile(`^(?:.*/)?ansible_collections/[^/]+/[^/]+`)
)

// usesOfHostsAddress names each file git tracks that has the key on a line that is no comment, pages aside.
func usesOfHostsAddress(root string) ([]Unsettled, error) {
	files, err := gitFiles(root, "ls-files", "--cached")
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	var out []Unsettled
	for _, f := range slices.Compact(files) {
		if strings.EqualFold(path.Ext(f), ".md") {
			continue
		}
		file := filepath.Join(root, filepath.FromSlash(f))
		if info, err := os.Lstat(file); os.IsNotExist(err) || err == nil && !info.Mode().IsRegular() {
			continue
		} else if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if !hostsAddressWord.MatchString(line) || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
				continue
			}
			advice := "Take it out"
			if folder := collectionFolder.FindString(path.Dir(f)); folder != "" {
				advice = fmt.Sprintf("It is in a copy of a collection, so don't edit it: put a version without the name there, or stop tracking the copy with `git rm -r --cached %s` if `mise run ansible-deps` installs it", folder)
			} else if strings.Contains(path.Base(f), ".sops.") {
				advice += " with `sops edit`"
			}
			out = append(out, Unsettled{File: f, Kind: Rechecked, Why: fmt.Sprintf(
				"conflict: line %d has %s, the hosts' own address, which has no effect any more. %s; hosts send to observability.ingest in %s",
				i+1, hostsAddressKey, advice, projectFile)})
			break
		}
	}
	return out, nil
}
