// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package tofu runs OpenTofu in a cluster's root module, with the encryption and credentials its state needs.
package tofu

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// encryption makes OpenTofu refuse to read or write a state or a plan that isn't encrypted with the passphrase.
//
//go:embed encryption.tmpl
var encryption string

// Root is a cluster's root module, ready to run.
type Root struct {
	// Rel is the module's folder, relative to the project's root.
	Rel string

	env     tool.Env
	cluster string
}

// Open decrypts what the cluster's state needs: its passphrase, and the bucket's credentials when the root has them.
func Open(ctx context.Context, env tool.Env, cluster string) (Root, error) {
	r := Root{Rel: "tofu/clusters/" + cluster, env: env, cluster: cluster}
	if info, err := os.Stat(filepath.Join(env.Root(), r.Rel)); err != nil || !info.IsDir() {
		return r, fmt.Errorf("no root module for %s: %s", cluster, r.Rel)
	}
	passphrase, err := secrets.Value(ctx, env, r.Rel+"/state.sops.yaml", "passphrase")
	if err != nil {
		return r, err
	}
	r.env = r.env.With("TF_ENCRYPTION", fmt.Sprintf(encryption, passphrase))
	backend := r.Rel + "/backend.sops.yaml"
	if _, err := os.Stat(filepath.Join(env.Root(), backend)); err == nil {
		for variable, key := range map[string]string{"AWS_ACCESS_KEY_ID": "access_key_id", "AWS_SECRET_ACCESS_KEY": "secret_access_key"} {
			value, err := secrets.Value(ctx, env, backend, key)
			if err != nil {
				return r, err
			}
			r.env = r.env.With(variable, string(value))
		}
	}
	dir, err := access.RuntimeDir(ctx, env, cluster)
	if err != nil {
		return r, err
	}
	build := filepath.Join(dir, "build")
	if err := os.MkdirAll(build, 0o700); err != nil {
		return r, err
	}
	r.env = r.env.With("TF_VAR_build_dir", build)
	return r, nil
}

// NeedsCertificate says whether the tofu command evaluates the configuration, which needs a Talos certificate.
func NeedsCertificate(command string) bool {
	return !slices.Contains([]string{"init", "fmt", "validate", "version", "providers", "state", "output", "show"}, command)
}

// WithCertificate returns the root with a fresh Talos client certificate, valid two hours.
func (r Root) WithCertificate(ctx context.Context) (Root, error) {
	c, err := access.Mint(ctx, r.env, r.cluster, access.AdminRole, 2)
	if err != nil {
		return r, err
	}
	client, err := c.JSON()
	r.env = r.env.With("TF_VAR_talos_client", client)
	return r, err
}

// Command is tofu with args in the root.
func (r Root) Command(ctx context.Context, args ...string) *exec.Cmd {
	return r.env.Command(ctx, "tofu", append([]string{"-chdir=" + filepath.Join(r.env.Root(), r.Rel)}, args...)...)
}

// LockFile is the root's provider lock file, relative to the project's root.
func (r Root) LockFile() string { return r.Rel + "/.terraform.lock.hcl" }

// Init prepares the root's providers and modules, and says whether that changed the lock file.
func (r Root) Init(ctx context.Context) (lockChanged bool, err error) {
	lock := filepath.Join(r.env.Root(), r.LockFile())
	before, _ := os.ReadFile(lock)
	cmd := r.Command(ctx, "init", "-input=false")
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("tofu init: %w\n%s", err, bytes.TrimSpace(out))
	}
	after, _ := os.ReadFile(lock)
	return !bytes.Equal(before, after), nil
}

// ErrPreventDestroy is why a plan fails that would destroy or replace a resource with prevent_destroy.
var ErrPreventDestroy = errors.New("the plan would destroy a resource with prevent_destroy")

// Plan shows the plan on stdout, saves it to file, and says whether it has changes. What tofu writes to stderr follows once it ends.
func (r Root) Plan(ctx context.Context, file string, stdout, stderr io.Writer) (changes bool, err error) {
	var said bytes.Buffer
	err = r.show(ctx, stdout, &said, "plan", "-input=false", "-detailed-exitcode", "-out="+file)
	stderr.Write(said.Bytes())
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return true, nil
	}
	if err != nil && ctx.Err() == nil && bytes.Contains(said.Bytes(), []byte("prevent_destroy")) {
		return false, fmt.Errorf("%w: %w", err, ErrPreventDestroy)
	}
	return false, err
}

// Apply makes the changes of the plan saved in file.
func (r Root) Apply(ctx context.Context, file string, stdout, stderr io.Writer) error {
	return r.show(ctx, stdout, stderr, "apply", "-input=false", file)
}

func (r Root) show(ctx context.Context, stdout, stderr io.Writer, args ...string) error {
	cmd := r.Command(ctx, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("tofu %s: %w", args[0], err)
	}
	return nil
}

// Exec replaces this process with tofu: its input, signals and exit code are tofu's. It returns only an error.
func (r Root) Exec(args ...string) error {
	cmd := r.Command(context.Background(), args...)
	if !filepath.IsAbs(cmd.Path) {
		return errors.New("tofu is not on PATH: run mise install in the project")
	}
	return syscall.Exec(cmd.Path, cmd.Args, cmd.Env)
}
