// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

type robotKey struct{ Name, Fingerprint, Data string }
type keyRow struct{ Key robotKey }

var fingerprint = regexp.MustCompile(`^([0-9a-f]{2}:){15}[0-9a-f]{2}$`)
var keyMaterial = regexp.MustCompile(`AAAA[A-Za-z0-9+/]{20,}={0,2}`)

func (r robot) keyList(ctx context.Context) ([]keyRow, error) {
	var rows []keyRow
	err := r.get(ctx, "/key", &rows)
	if errors.Is(err, emptyKeyStore) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, errors.New("invalid Robot key list")
	}
	return rows, nil
}

func robotKeyBlob(data string) ([]byte, error) {
	fields := strings.Fields(data)
	if len(fields) < 2 {
		return nil, errors.New("incomplete Robot key data")
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	// The wire type precedes the algorithm-specific fields even for unfamiliar key types.
	prefix := binary.BigEndian.AppendUint32(nil, uint32(len(fields[0])))
	prefix = append(prefix, fields[0]...)
	if err != nil || len(blob) <= len(prefix) || !bytes.HasPrefix(blob, prefix) {
		return nil, errors.New("invalid Robot key data")
	}
	return blob, nil
}

func compareKeys(admins []project.AdminSSHKey, rows []keyRow) ([]project.AdminSSHKey, []robotKey, error) {
	local := map[string]project.AdminSSHKey{}
	blobs := map[string]bool{}
	for _, a := range admins {
		fp := ssh.FingerprintLegacyMD5(a.Public)
		if _, ok := local[fp]; ok {
			return nil, nil, errors.New("duplicate admin SSH fingerprint")
		}
		local[fp] = a
		blobs[string(a.Public.Marshal())] = true
	}
	var extra []robotKey
	seen := map[string]bool{}
	for _, row := range rows {
		k := row.Key
		fp := strings.ToLower(k.Fingerprint)
		if k.Name == "" || !fingerprint.MatchString(fp) || seen[fp] {
			return nil, nil, errors.New("invalid or incomplete Robot key inventory")
		}
		seen[fp] = true
		blob, err := robotKeyBlob(k.Data)
		if err != nil {
			return nil, nil, err
		}
		if a, ok := local[fp]; ok {
			if !bytes.Equal(blob, a.Public.Marshal()) {
				return nil, nil, errors.New("Robot key conflicts with admin fingerprint")
			}
			continue
		}
		if blobs[string(blob)] {
			return nil, nil, errors.New("Robot fingerprint conflicts with admin key")
		}
		k.Fingerprint = fp
		extra = append(extra, k)
	}
	var missing []project.AdminSSHKey
	for _, a := range admins {
		if !seen[ssh.FingerprintLegacyMD5(a.Public)] {
			missing = append(missing, a)
		}
	}
	slices.SortFunc(extra, func(a, b robotKey) int { return strings.Compare(a.Fingerprint, b.Fingerprint) })
	return missing, extra, nil
}

func (r robot) addKey(ctx context.Context, a project.AdminSSHKey) error {
	form := url.Values{"name": {a.Name}, "data": {a.Data}}
	var row keyRow
	if err := r.request(ctx, http.MethodPost, "/key", strings.NewReader(form.Encode()), &row); err != nil {
		return err
	}
	if strings.ToLower(row.Key.Fingerprint) != ssh.FingerprintLegacyMD5(a.Public) {
		return errors.New("Robot did not confirm the requested fingerprint")
	}
	return nil
}

// Keys previews or adds missing admin SSH keys in Robot.
func Keys(ctx context.Context, root string, out io.Writer, apply bool) error {
	admins, err := project.AdminSSHKeys(root)
	if err != nil {
		return err
	}
	r, err := accountRobot(ctx, root)
	if err != nil {
		return err
	}
	rows, err := r.keyList(ctx)
	if err != nil {
		return err
	}
	missing, extra, err := compareKeys(admins, rows)
	if err != nil {
		return err
	}
	for _, k := range extra {
		name := keyMaterial.ReplaceAllString(k.Name, "[redacted]")
		if strings.Contains(name, r.password) || strings.Contains(name, r.user) || strings.Contains(name, base64.StdEncoding.EncodeToString([]byte(r.user+":"+r.password))) {
			name = "[redacted]"
		}
		fmt.Fprintf(out, "Robot-only: %q %s\n", name, k.Fingerprint)
	}
	if len(missing) == 0 {
		fmt.Fprintln(out, "No missing admin SSH keys.")
	}
	for i, a := range missing {
		fp := ssh.FingerprintLegacyMD5(a.Public)
		if !apply {
			fmt.Fprintf(out, "Missing: %s %s\n", a.Name, fp)
			continue
		}
		if err := r.addKey(ctx, a); err != nil {
			state := "Uncertain"
			var refused rejection
			if errors.As(err, &refused) {
				state = "Failed"
			}
			fmt.Fprintf(out, "%s: %s %s\n", state, a.Name, fp)
			for _, left := range missing[i+1:] {
				fmt.Fprintf(out, "Unattempted: %s\n", left.Name)
			}
			return fmt.Errorf("%w. Check Robot and preview again before retrying", err)
		}
		fmt.Fprintf(out, "Added: %s %s\n", a.Name, fp)
	}
	return nil
}
