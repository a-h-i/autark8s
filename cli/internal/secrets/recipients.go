// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Drift is a secrets file whose recipients are not those its rule in .sops.yaml names.
type Drift struct {
	// Path is relative to the project's root.
	Path string
	// Extra are the recipients the rule doesn't name, Missing those the file lacks.
	Extra, Missing []string
	// Err says why the file can't be compared: it is not encrypted, or no rule matches its path.
	Err error
}

// Failure is a file that could not be re-encrypted, and why.
type Failure struct {
	Path string
	Err  error
	// Retry says an admin who can decrypt the file can re-encrypt it; else Err says what the file needs.
	Retry bool
}

// Drifts compares every secrets file git lists in the project, tracked or not yet added, with .sops.yaml, and
// returns those that differ, in order. It decrypts nothing and needs no key.
func Drifts(ctx context.Context, env tool.Env) ([]Drift, error) {
	root := env.Root()
	rules, err := readRules(filepath.Join(root, sopsConfig))
	if err != nil {
		return nil, err
	}
	files, err := secretFiles(ctx, env)
	if err != nil {
		return nil, err
	}
	var drifts []Drift
	for _, rel := range files {
		d := compare(root, rel, rules)
		if d.Err != nil || len(d.Extra) > 0 || len(d.Missing) > 0 {
			drifts = append(drifts, d)
		}
	}
	return drifts, nil
}

// ReEncrypt gives every secrets file that Drifts returns the recipients .sops.yaml names. A file that loses a recipient
// gets a new data key in the same write, so that recipient can't read it with the key it had. It returns the files it
// re-encrypted and those it could not, relative to root and in order.
func ReEncrypt(ctx context.Context, env tool.Env) ([]string, []Failure, error) {
	drifts, err := Drifts(ctx, env)
	if err != nil || len(drifts) == 0 {
		return nil, nil, err
	}
	var done []string
	var failed []Failure
	for _, d := range drifts {
		if ctx.Err() != nil {
			return done, failed, fmt.Errorf("%w: %d of %d secrets re-encrypted", ctx.Err(), len(done), len(drifts))
		}
		err := d.Err
		if err == nil {
			_, err = env.Output(ctx, nil, "sops", d.fix(env.Root())...)
			if err != nil && ctx.Err() != nil {
				// sops writes in place.
				return done, failed, fmt.Errorf("%w: %d of %d secrets re-encrypted, and %s may be too", ctx.Err(), len(done), len(drifts), d.Path)
			}
		}
		if err != nil {
			failed = append(failed, Failure{d.Path, err, d.Err == nil})
			continue
		}
		done = append(done, d.Path)
	}
	return done, failed, nil
}

// fix is the sops command that gives the file its rule's recipients.
func (d Drift) fix(root string) []string {
	config := []string{"--config", filepath.Join(root, sopsConfig)}
	if len(d.Extra) == 0 {
		return append(config, "updatekeys", "-y", d.Path)
	}
	args := append(config, "rotate", "-i", "--rm-age", strings.Join(d.Extra, ","))
	if len(d.Missing) > 0 {
		args = append(args, "--add-age", strings.Join(d.Missing, ","))
	}
	return append(args, d.Path)
}

func compare(root, rel string, rules []rule) Drift {
	d := Drift{Path: rel}
	have, err := fileRecipients(filepath.Join(root, rel))
	if err != nil {
		d.Err = err
		return d
	}
	i := slices.IndexFunc(rules, func(r rule) bool { return r.path.MatchString(rel) })
	if i < 0 {
		d.Err = fmt.Errorf("no rule of %s matches its path, so a removed admin may still read it: move it to a path a rule matches, or delete it", sopsConfig)
		return d
	}
	d.Extra, d.Missing = without(have, rules[i].recipients), without(rules[i].recipients, have)
	return d
}

// without are the keys of a that b lacks.
func without(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(k string) bool { return slices.Contains(b, k) })
}

// fileRecipients are the age recipients the file at path is encrypted to.
func fileRecipients(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file struct {
		SOPS *struct {
			Age []struct {
				Recipient string `yaml:"recipient"`
			} `yaml:"age"`
		} `yaml:"sops"`
	}
	if err := decode(raw, &file); err != nil {
		return nil, err
	}
	if file.SOPS == nil {
		return nil, errors.New("it is not encrypted: encrypt it with `sops encrypt -i`, and change its values if it was ever committed")
	}
	var keys []string
	for _, a := range file.SOPS.Age {
		keys = append(keys, a.Recipient)
	}
	return keys, nil
}

// rule is a creation rule of .sops.yaml: the paths it matches and the age recipients it names.
type rule struct {
	path       *regexp.Regexp
	recipients []string
}

// readRules reads the creation rules of the SOPS configuration at path, as `autark8s secret sync` writes them, in order.
func readRules(path string) ([]rule, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file struct {
		Rules []struct {
			Path string `yaml:"path_regex"`
			Age  any    `yaml:"age"` // a list, or one text with commas between them
		} `yaml:"creation_rules"`
	}
	if err := decode(raw, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var rules []rule
	for _, r := range file.Rules {
		re, err := regexp.Compile(r.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		recipients, err := ageRecipients(r.Age)
		if err != nil {
			return nil, fmt.Errorf("%s: the rule for %s: %w", path, r.Path, err)
		}
		rules = append(rules, rule{re, recipients})
	}
	return rules, nil
}

// ageRecipients reads a rule's age recipients: a list, or one text with commas between them.
func ageRecipients(field any) ([]string, error) {
	var keys []string
	switch v := field.(type) {
	case nil:
	case string:
		for _, k := range strings.Split(v, ",") {
			keys = append(keys, strings.TrimSpace(k))
		}
	case []any:
		for _, item := range v {
			k, ok := item.(string)
			if !ok {
				return nil, errors.New("an age recipient is not text")
			}
			keys = append(keys, k)
		}
	default:
		return nil, errors.New("age is no list of recipients")
	}
	return keys, nil
}

// decode reads the first document of raw into v.
func decode(raw []byte, v any) error {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return err
	}
	return file.Docs()[0].Decode(v)
}
