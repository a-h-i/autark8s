// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// compare.go finds every difference between an updated project and a new one.

package main

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

// side is one of the two projects a comparison reads.
type side struct {
	Root string
	// Release is the version the project pins, which stands for the same place in the other.
	Release string
	// Digests are that version's, which its pins must have.
	Digests digests
	// Open decrypts a secret file and returns its content.
	Open func(root, file string) ([]byte, error)
	// CRLF are files whose CRLF line ends count as LF.
	CRLF []string
	// Ended are files whose one last newline does not count.
	Ended []string
}

// digests are those of a version's artifacts.
type digests struct{ Platform, Modules string }

// random is what differs between any two projects of one version.
var random = []struct {
	pattern *regexp.Regexp
	name    string
}{
	{regexp.MustCompile(`(?s)-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----`), "<certificate>"},
	{regexp.MustCompile(`(?m)^exclude-newer = "[^"]*"(\r?)$`), `exclude-newer = "<time>"$1`},
	{regexp.MustCompile(`(path = "\.mise/locks/[^"]*", digest = )"sha256:[0-9a-f]{64}"`), `$1"<digest>"`},
}

// compare returns a line for each difference, starting with the file's name.
func compare(updated, fresh side) ([]string, error) {
	a, err := tracked(updated.Root)
	if err != nil {
		return nil, err
	}
	b, err := tracked(fresh.Root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range []side{updated, fresh} {
		wrong, err := s.wrongDigests()
		if err != nil {
			return nil, err
		}
		out = append(out, wrong...)
	}
	for _, f := range a {
		if !slices.Contains(b, f) {
			if _, err := updated.read(f); err != nil {
				return nil, err
			}
			out = append(out, f+": only the updated project has it")
		}
	}
	for _, f := range b {
		if !slices.Contains(a, f) {
			out = append(out, f+": only the new project has it")
			continue
		}
		was, err := updated.read(f)
		if err != nil {
			return nil, err
		}
		is, err := fresh.read(f)
		if err != nil {
			return nil, err
		}
		for _, l := range without(was, is) {
			out = append(out, fmt.Sprintf("%s: only updated: %s", f, l))
		}
		for _, l := range without(is, was) {
			out = append(out, fmt.Sprintf("%s: only new: %s", f, l))
		}
		if slices.Equal(was, is) || len(without(was, is))+len(without(is, was)) > 0 {
			continue
		}
		out = append(out, f+": the same lines in another order")
	}
	return out, nil
}

// tracked lists the files git tracks at root.
func tracked(root string) ([]string, error) {
	raw, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("list the files of %s: %w", root, err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00"), nil
}

var (
	modulePin   = regexp.MustCompile(regexp.QuoteMeta(release.ModuleArtifact) + `[^"\s]*[?&]digest=([^"&\s]+)`)
	platformURL = regexp.MustCompile(`(?m)^\s*url: ` + regexp.QuoteMeta(release.PlatformArtifact) + `\r?$`)
	digestValue = regexp.MustCompile(`(?m)^\s*digest: (\S+)\r?$`)
)

// wrongDigests returns a line for each pin of the platform or its modules that is not on the digest of the project's version.
func (s side) wrongDigests() ([]string, error) {
	files, err := tracked(s.Root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(s.Root, f))
		if err != nil {
			return nil, err
		}
		check := func(what string, pin *regexp.Regexp, want string) {
			for _, m := range pin.FindAllStringSubmatch(string(raw), -1) {
				if m[1] != want {
					out = append(out, fmt.Sprintf("%s: the %s digest is %s, and %s has %s", f, what, m[1], s.Release, want))
				}
			}
		}
		check("modules'", modulePin, s.Digests.Modules)
		if platformURL.Match(raw) {
			check("platform's", digestValue, s.Digests.Platform)
		}
	}
	return out, nil
}

var (
	recipient = regexp.MustCompile(`age1[0-9a-z]{58,}`)
	named     = regexp.MustCompile(`&(\S+) (age1[0-9a-z]+)`)
)

// withNames puts the name .sops.yaml has for it in place of each age recipient in text.
func (s side) withNames(text string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(s.Root, ".sops.yaml"))
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	names := map[string]string{}
	for _, m := range named.FindAllStringSubmatch(string(raw), -1) {
		names[m[2]] = m[1]
	}
	return recipient.ReplaceAllStringFunc(text, func(key string) string {
		return "<age recipient " + cmp.Or(names[key], "without a name") + ">"
	}), nil
}

// recipientsOf returns a line for each recipient an encrypted file has.
func recipientsOf(raw []byte) ([]string, error) {
	var doc struct {
		Sops struct {
			Age []struct{ Recipient string }
		}
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	var out []string
	for _, r := range doc.Sops.Age {
		out = append(out, "encrypted to "+r.Recipient)
	}
	return out, nil
}

// read returns what the file says, a line for each thing: YAML and TOML as data with the comments after it, any other file as it is.
func (s side) read(file string) ([]string, error) {
	path := filepath.Join(s.Root, file)
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if slices.Contains(s.CRLF, file) {
		raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	}
	if slices.Contains(s.Ended, file) {
		raw = bytes.TrimSuffix(raw, []byte("\n"))
	}
	secret := strings.Contains(filepath.Base(file), ".sops.") && filepath.Base(file) != ".sops.yaml"
	var out []string
	if secret {
		if out, err = recipientsOf(raw); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if raw, err = s.Open(s.Root, file); err != nil {
			return nil, fmt.Errorf("%s does not decrypt: %w", path, err)
		}
	}
	recipients := len(out)
	text := strings.NewReplacer(s.Digests.Platform, "<platform digest>", s.Digests.Modules, "<modules digest>").Replace(string(raw))
	for _, r := range random {
		text = r.pattern.ReplaceAllString(text, r.name)
	}
	if !strings.Contains(file, "lock") {
		text = s.withoutRelease(text)
	}
	switch filepath.Ext(file) {
	case ".yaml", ".yml":
		var lines []string
		lines, err = yamlLines(text, secret)
		out = append(out, lines...)
	case ".toml":
		var doc map[string]any
		if err = toml.Unmarshal([]byte(text), &doc); err == nil {
			out = flatten("", doc)
		}
		out = append(out, comments(text)...)
	default:
		out = strings.Split(text, "\n")
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	joined, err := s.withNames(strings.Join(out, "\x00"))
	if err != nil {
		return nil, err
	}
	out = strings.Split(joined, "\x00")
	slices.Sort(out[:recipients])
	return append(out, fmt.Sprintf("executable: %t", info.Mode()&0o111 != 0)), nil
}

// withoutRelease puts a placeholder where the project names its own release.
func (s side) withoutRelease(text string) string {
	bare := regexp.QuoteMeta(strings.TrimPrefix(s.Release, "v"))
	text = regexp.MustCompile(`(^|[^\w.-])v`+bare+`($|[^\w.-])`).ReplaceAllString(text, "${1}<release>${2}")
	return regexp.MustCompile(`(autark8s-[a-z]+)-`+bare+`\.tar\.gz`).ReplaceAllString(text, "$1-<release>.tar.gz")
}

// yamlLines returns a line for each value of the documents, without what a secret one hides, and each comment.
func yamlLines(text string, secret bool) ([]string, error) {
	var out []string
	dec := yaml.NewDecoder(bytes.NewBufferString(text))
	for i := 0; ; i++ {
		var doc any
		err := dec.Decode(&doc)
		if err != nil && err.Error() == "EOF" {
			return append(out, comments(text)...), nil
		}
		if err != nil {
			return nil, err
		}
		if secret {
			doc = withoutSecrets(doc)
		}
		out = append(out, flatten(fmt.Sprintf("document %d", i), doc)...)
	}
}

// withoutSecrets hides each value, but not what says which object a Kubernetes manifest is.
func withoutSecrets(doc any) any {
	object, ok := doc.(map[string]any)
	if !ok || object["apiVersion"] == nil || object["kind"] == nil {
		return hidden(doc)
	}
	out := map[string]any{}
	for key, value := range object {
		if !slices.Contains([]string{"apiVersion", "kind", "metadata", "type"}, key) {
			value = hidden(value)
		}
		out[key] = value
	}
	return out
}

func hidden(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			out[key] = hidden(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = hidden(item)
		}
		return out
	default:
		return "<secret>"
	}
}

var commentLine = regexp.MustCompile(`(^|\s)#.*$`)

// comments returns the text's comments, sorted.
func comments(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if c := strings.TrimSpace(commentLine.FindString(l)); c != "" {
			out = append(out, "comment "+c)
		}
	}
	slices.Sort(out)
	return out
}

var plainKey = regexp.MustCompile(`^[\w/-]+$`)

// flatten returns a line for each value below path, sorted: a map's keys and the lists order means nothing in.
func flatten(path string, value any) []string {
	var out []string
	switch v := value.(type) {
	case map[string]any:
		if len(v) == 0 {
			return []string{path + " = {}"}
		}
		for key, item := range v {
			if !plainKey.MatchString(key) {
				key = fmt.Sprintf("[%q]", key)
			}
			out = append(out, flatten(path+"."+key, item)...)
		}
		slices.Sort(out)
	case []any:
		if len(v) == 0 {
			return []string{path + " = []"}
		}
		for i, item := range v {
			name := fmt.Sprint(i)
			if m, ok := item.(map[string]any); ok && m["alert"] != nil {
				name = fmt.Sprint(m["alert"])
			} else if ok && m["record"] != nil {
				name = fmt.Sprint(m["record"])
			} else if text, ok := item.(string); ok && (strings.HasSuffix(path, ".resources") || strings.HasSuffix(path, ".components")) {
				name = text
			}
			out = append(out, flatten(path+"["+name+"]", item)...)
		}
	case string:
		out = []string{fmt.Sprintf("%s = %q", path, v)}
	default:
		out = []string{fmt.Sprintf("%s = %v", path, v)}
	}
	return out
}

// without returns the lines of a that b does not have as often.
func without(a, b []string) []string {
	count := map[string]int{}
	for _, l := range b {
		count[l]++
	}
	var out []string
	for _, l := range a {
		if count[l]--; count[l] < 0 {
			out = append(out, l)
		}
	}
	return out
}
