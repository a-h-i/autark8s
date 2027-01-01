// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package tofu runs OpenTofu in a project's root modules, with the encryption and credentials their state needs.
package tofu

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/terminal"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// encryption makes OpenTofu refuse to read or write a state or a plan that isn't encrypted with the passphrase.
//
//go:embed encryption.tmpl
var encryption string

// passphraseEscape writes a passphrase so that the encryption's quoted string reads it back as it is.
var passphraseEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\u0024`, "%", `\u0025`)

// Root is a root module of the project, ready to run.
type Root struct {
	// Rel is the module's folder, relative to the project's root.
	Rel string

	env tool.Env
	// cluster is the cluster the root builds, or "".
	cluster string
}

// Open decrypts what the state of root, a folder under tofu/, needs. The root of a cluster in the topology is opened as that cluster's.
func Open(ctx context.Context, env tool.Env, root string) (Root, error) {
	r, err := open(ctx, env, root)
	if err != nil {
		return r, err
	}
	clusters, err := topology.Clusters(env.Root())
	if err != nil {
		return r, err
	}
	cluster, isCluster := topology.TofuCluster(r.Rel)
	if !isCluster || !slices.Contains(clusters, cluster) {
		return r, nil
	}
	return r.of(ctx, cluster)
}

// OpenCluster opens the root of a cluster, with the build folder its modules write to.
func OpenCluster(ctx context.Context, env tool.Env, cluster string) (Root, error) {
	root, err := filepath.Rel("tofu", topology.TofuDir("", cluster))
	if err != nil {
		return Root{}, err
	}
	r, err := open(ctx, env, root)
	if err != nil {
		return r, err
	}
	return r.of(ctx, cluster)
}

// open decrypts the root's passphrase, and the bucket's credentials when the root has them.
func open(ctx context.Context, env tool.Env, root string) (Root, error) {
	rel, err := locate(env.Root(), root)
	r := Root{Rel: rel, env: env}
	if err != nil {
		return r, err
	}
	state := rel + "/state.sops.yaml"
	if _, err := os.Stat(filepath.Join(env.Root(), state)); errors.Is(err, os.ErrNotExist) {
		return r, fmt.Errorf("%s has no state.sops.yaml, whose passphrase encrypts its state: make it with `autark8s secret new %s passphrase`, then fill it in", rel, state)
	}
	passphrase, err := secrets.Value(ctx, env, state, "passphrase")
	if err != nil {
		return r, err
	}
	if bytes.ContainsFunc(passphrase, unicode.IsControl) {
		return r, fmt.Errorf("the passphrase in %s holds a control character, such as a newline or a tab: make it one line of plain text", state)
	}
	r.env = r.env.With("TF_ENCRYPTION", fmt.Sprintf(encryption, passphraseEscape.Replace(string(passphrase))))
	backend := rel + "/backend.sops.yaml"
	if _, err := os.Stat(filepath.Join(env.Root(), backend)); err == nil {
		for variable, key := range map[string]string{"AWS_ACCESS_KEY_ID": "access_key_id", "AWS_SECRET_ACCESS_KEY": "secret_access_key"} {
			value, err := secrets.Value(ctx, env, backend, key)
			if err != nil {
				return r, err
			}
			r.env = r.env.With(variable, string(value))
		}
	}
	return r, nil
}

// Roots are the folders under tofu/ that have a state.sops.yaml that is a regular file or a link to one, by their path from there; dot folders are not searched.
func Roots(projectRoot string) ([]string, error) {
	var roots []string
	dir := os.DirFS(filepath.Join(projectRoot, "tofu"))
	err := fs.WalkDir(dir, ".", func(file string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && file != "." && strings.HasPrefix(entry.Name(), "."):
			return fs.SkipDir
		case entry.Name() == "state.sops.yaml" && file != entry.Name():
			if info, err := fs.Stat(dir, file); err == nil && info.Mode().IsRegular() {
				roots = append(roots, path.Dir(file))
			}
		}
		return nil
	})
	slices.Sort(roots)
	return roots, err
}

// locate returns the folder of root relative to the project, links resolved, once it knows it is a folder under tofu/.
func locate(projectRoot, root string) (string, error) {
	if err := checkInside(root, root); err != nil {
		return "", err
	}
	missing := fmt.Errorf("no root module: tofu/%s", filepath.ToSlash(filepath.Clean(root)))
	base, err := filepath.EvalSymlinks(filepath.Join(projectRoot, "tofu"))
	if errors.Is(err, os.ErrNotExist) {
		return "", missing
	} else if err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(base, root))
	if errors.Is(err, os.ErrNotExist) {
		return "", missing
	} else if err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", missing
	}
	rel, err := filepath.Rel(base, dir)
	if err != nil {
		return "", err
	}
	return "tofu/" + filepath.ToSlash(rel), checkInside(root, rel)
}

// checkInside refuses rel, the folder that root names relative to tofu/, when it is not in tofu/.
func checkInside(root, rel string) error {
	if !filepath.IsLocal(rel) || filepath.Clean(rel) == "." {
		return fmt.Errorf("%q is not a folder under tofu/: name a root by its path from there, such as clusters/ci", root)
	}
	return nil
}

// of makes r the cluster's root, with the build folder its modules write to.
func (r Root) of(ctx context.Context, cluster string) (Root, error) {
	dir, err := runtimedir.Cluster(ctx, r.env, cluster)
	if err != nil {
		return r, err
	}
	build := filepath.Join(dir, "build")
	if err := os.MkdirAll(build, 0o700); err != nil {
		return r, err
	}
	r.cluster, r.env = cluster, r.env.With("TF_VAR_build_dir", build)
	return r, nil
}

// NeedsCertificate says whether the tofu command evaluates the configuration, which needs a Talos certificate.
func NeedsCertificate(command string) bool {
	return !slices.Contains([]string{"init", "fmt", "validate", "version", "providers", "state", "output", "show"}, command)
}

// WithCertificate returns a cluster's root with a fresh Talos client certificate, valid two hours, and any other root as it is.
func (r Root) WithCertificate(ctx context.Context) (Root, error) {
	if r.cluster == "" {
		return r, nil
	}
	c, err := access.Mint(ctx, r.env, r.cluster, access.AdminRole, 2)
	if err != nil {
		return r, err
	}
	client, err := c.JSON()
	r.env = r.env.With("TF_VAR_talos_client", client)
	return r, err
}

// Command is tofu with args in the root.
func (r Root) Command(ctx context.Context, args ...string) tool.Cmd {
	return r.env.Command(ctx, "tofu", r.args(args...)...)
}

func (r Root) args(args ...string) []string {
	return append([]string{"-chdir=" + filepath.Join(r.env.Root(), r.Rel)}, args...)
}

// LockFile is the root's provider lock file, relative to the project's root.
func (r Root) LockFile() string { return r.Rel + "/.terraform.lock.hcl" }

// Init prepares the root's providers and modules, and says whether that changed the lock file.
func (r Root) Init(ctx context.Context) (lockChanged bool, err error) {
	lock := filepath.Join(r.env.Root(), r.LockFile())
	before, _ := os.ReadFile(lock)
	cmd := r.Command(ctx, "init", "-input=false", "-no-color")
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		err = fmt.Errorf("tofu init: %w", err)
		return false, &tool.Quoted{Text: fmt.Sprintf("%v\n%s", err, bytes.TrimSpace(out)), Err: err}
	}
	after, _ := os.ReadFile(lock)
	return !bytes.Equal(before, after), nil
}

// Plan shows the plan on stdout, saves it to file, and says whether it has changes. What tofu writes to stderr follows once it ends.
func (r Root) Plan(ctx context.Context, file string, stdout, stderr io.Writer) (changes bool, err error) {
	var said bytes.Buffer
	changes, err = r.plan(ctx, file, stdout, &said)
	terminal.Raw(stderr).Write(said.Bytes())
	return changes, err
}

// plan runs tofu plan with the arguments more.
func (r Root) plan(ctx context.Context, file string, stdout, stderr io.Writer, more ...string) (changes bool, err error) {
	err = r.show(ctx, stdout, stderr, append([]string{"plan", "-input=false", "-detailed-exitcode", "-out=" + file}, more...)...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return true, nil
	}
	return false, err
}

// PlanQuietly is Plan that shows only OpenTofu's warnings, on stderr, and all that it says where it fails.
func (r Root) PlanQuietly(ctx context.Context, file string, stdout, stderr io.Writer) (changes bool, err error) {
	log := file + ".log"
	var shown, said bytes.Buffer
	changes, err = r.plan(ctx, file, &shown, &said, "-json-into="+log)
	warnings, unread := readWarnings(log)
	if err != nil || unread != nil {
		_, _ = terminal.Raw(stdout).Write(shown.Bytes())
	} else {
		_, _ = io.WriteString(stderr, warnings)
	}
	_, _ = terminal.Raw(stderr).Write(said.Bytes())
	return changes, err
}

// readWarnings is the warnings in a log that OpenTofu wrote as JSON, one object a line.
func readWarnings(log string) (string, error) {
	raw, err := os.ReadFile(log)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for line := range bytes.Lines(raw) {
		var entry struct {
			Diagnostic struct {
				Severity, Summary, Detail, Address string
				Range                              struct {
					Filename string
					Start    struct{ Line int }
				}
			}
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			return "", err
		}
		d := entry.Diagnostic
		if d.Severity != "warning" {
			continue
		}
		fmt.Fprintf(&text, "OpenTofu warns: %s\n", d.Summary)
		if d.Address != "" {
			fmt.Fprintf(&text, "  with %s\n", d.Address)
		}
		if d.Range.Filename != "" {
			fmt.Fprintf(&text, "  on %s line %d\n", d.Range.Filename, d.Range.Start.Line)
		}
		for detail := range strings.Lines(d.Detail) {
			fmt.Fprintf(&text, "  %s\n", strings.TrimRight(detail, "\n"))
		}
	}
	return text.String(), nil
}

// Apply makes the changes of the plan saved in file.
func (r Root) Apply(ctx context.Context, file string, stdout, stderr io.Writer) error {
	return r.show(ctx, stdout, stderr, "apply", "-input=false", file)
}

func (r Root) show(ctx context.Context, stdout, stderr io.Writer, args ...string) error {
	cmd := r.Command(ctx, args...)
	cmd.Stdout, cmd.Stderr = terminal.Raw(stdout), terminal.Raw(stderr)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("tofu %s: %w", args[0], err)
	}
	return nil
}

// Exec replaces this process with tofu: its input, signals and exit code are tofu's. It returns only an error.
func (r Root) Exec(ctx context.Context, args ...string) error {
	cmd := r.Command(ctx, args...)
	if !filepath.IsAbs(cmd.Path) {
		return errors.New("tofu is not on PATH: run mise install in the project")
	}
	return syscall.Exec(cmd.Path, cmd.Args, cmd.Env)
}
