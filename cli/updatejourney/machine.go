// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// machine.go runs commands in an environment of the journey's own, which reaches only the hosts it names.

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"filippo.io/age"
)

// tools are what the scripts and the CLI run, installed from each project's own pins.
const tools = "sops age talosctl opentofu yq cosign"

// hosts are where releases, tools, providers and their signatures come from. A DNS provider or a state bucket is none of them.
var hosts = []string{
	"github.com", "githubusercontent.com", "ghcr.io", "mise-versions.jdx.dev", "mise.jdx.dev", "mise.en.dev",
	"registry.opentofu.org", "sigstore.dev", "registry.npmjs.org", "pypi.org", "files.pythonhosted.org",
	"dl.k8s.io", "cdn.dl.k8s.io", "get.helm.sh", "api.osv.dev",
}

// machine is the environment commands run in.
type machine struct {
	// cache holds downloads and is kept between runs; work holds this run's projects.
	cache, work string
	env         []string

	mu      sync.Mutex
	refused []string
}

// newMachine makes the run's folders and keys, and starts the proxy every command's requests go through.
func newMachine(cache string) (*machine, error) {
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(cache, "run-")
	if err != nil {
		return nil, err
	}
	m := &machine{cache: cache, work: work}
	runtimeDir := filepath.Join(work, "run")
	if _, err := os.Stat("/dev/shm"); err == nil {
		if runtimeDir, err = os.MkdirTemp("/dev/shm", "update-journey-"); err != nil {
			return nil, err
		}
	} else if err := os.Mkdir(runtimeDir, 0o700); err != nil {
		return nil, err
	}
	for _, dir := range []string{"config", "home"} {
		if err := os.MkdirAll(filepath.Join(work, dir), 0o755); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Join(cache, "providers"), 0o755); err != nil {
		return nil, err
	}
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, err
	}
	keyFile, sshFile := filepath.Join(work, "age.key"), filepath.Join(work, "ada.pub")
	if err := os.WriteFile(keyFile, []byte(key.String()+"\n"), 0o600); err != nil {
		return nil, err
	}
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "ada@example.com", "-f", strings.TrimSuffix(sshFile, ".pub")).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ssh-keygen: %w: %s", err, out)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	go func() { _ = http.Serve(listener, http.HandlerFunc(m.proxy)) }()
	proxy := "http://" + listener.Addr().String()
	token := os.Getenv("GITHUB_TOKEN")
	m.env = []string{
		// The work folder is below the home folder, where v0.1's scripts want a project.
		"HOME=" + work, "LANG=C.UTF-8", "TERM=dumb", "XDG_RUNTIME_DIR=" + runtimeDir,
		"HTTPS_PROXY=" + proxy, "https_proxy=" + proxy, "HTTP_PROXY=" + proxy, "http_proxy=" + proxy, "NO_PROXY=", "no_proxy=",
		"GITHUB_TOKEN=" + token, "MISE_GITHUB_TOKEN=" + token,
		"MISE_DATA_DIR=" + filepath.Join(cache, "mise/data"), "MISE_CACHE_DIR=" + filepath.Join(cache, "mise/cache"),
		"MISE_STATE_DIR=" + filepath.Join(cache, "mise/state"), "MISE_CONFIG_DIR=" + filepath.Join(work, "config"),
		"MISE_SYSTEM_DIR=" + filepath.Join(work, "config"), "MISE_TRUSTED_CONFIG_PATHS=" + work, "MISE_YES=1",
		// mise reads no config above the run's folder, such as the person's own.
		"MISE_CEILING_PATHS=" + work,
		"MISE_EXEC_AUTO_INSTALL=0", "MISE_NOT_FOUND_AUTO_INSTALL=0",
		"TF_PLUGIN_CACHE_DIR=" + filepath.Join(cache, "providers"), "TF_PLUGIN_CACHE_MAY_BREAK_DEPENDENCY_LOCK_FILE=1",
		"SOPS_AGE_KEY_FILE=" + keyFile, "JOURNEY_AGE_RECIPIENT=" + key.Recipient().String(), "JOURNEY_SSH_KEY=" + sshFile,
		"JOURNEY_TOOLS=" + tools,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_SSH_COMMAND=false", "GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com",
	}
	return m, nil
}

// close removes what the run made outside its work folder, and the work folder too unless keep says otherwise.
func (m *machine) close(keep bool) {
	for _, v := range m.env {
		if dir, ok := strings.CutPrefix(v, "XDG_RUNTIME_DIR="); ok {
			_ = os.RemoveAll(dir)
		}
	}
	if !keep {
		_ = os.RemoveAll(m.work)
	}
}

// guardThisProcess sends the requests of the updates that run in this process the way the commands' go. It comes before any request.
func (m *machine) guardThisProcess() error {
	for _, v := range m.env {
		if name, value, _ := strings.Cut(v, "="); strings.HasSuffix(strings.ToUpper(name), "_PROXY") {
			if err := os.Setenv(name, value); err != nil {
				return err
			}
		}
	}
	return nil
}

// proxy passes a connection to one of hosts on, and refuses and records any other.
func (m *machine) proxy(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if r.Method != http.MethodConnect || !slices.ContainsFunc(hosts, func(h string) bool { return host == h || strings.HasSuffix(host, "."+h) }) {
		m.mu.Lock()
		m.refused = append(m.refused, host)
		m.mu.Unlock()
		http.Error(w, "the update journey does not reach "+host, http.StatusForbidden)
		return
	}
	far, err := net.Dial("tcp", r.Host)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer far.Close()
	near, early, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer near.Close()
	if _, err := io.WriteString(near, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	pipe := func(to net.Conn, from io.Reader) {
		_, _ = io.Copy(to, from)
		if half, ok := to.(*net.TCPConn); ok {
			_ = half.CloseWrite()
		}
		done <- struct{}{}
	}
	// The client may have sent its first bytes before the connection was taken over.
	go pipe(far, early)
	go pipe(near, far)
	<-done
	<-done
}

// checkHosts is an error when a command asked for a host the journey does not reach.
func (m *machine) checkHosts() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.refused) == 0 {
		return nil
	}
	slices.Sort(m.refused)
	return fmt.Errorf("something asked for a host the journey does not reach: %s", strings.Join(slices.Compact(m.refused), ", "))
}

// run runs a command in dir with the CLI in the folder cli, and returns what it printed.
func (m *machine) run(dir, cli, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(m.env), "JOURNEY_CLI="+cli, "PATH="+cli+":"+os.Getenv("PATH"))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// inProject runs a command as run does, with the project's own tools too.
func (m *machine) inProject(root, cli, name string, args ...string) (string, error) {
	script := `set -e; mise install --quiet $JOURNEY_TOOLS; tools=$(mise env -s bash); eval "$tools"; PATH=$JOURNEY_CLI:$PATH; exec "$@"`
	return m.run(root, cli, "bash", append([]string{"-c", script, "bash", name}, args...)...)
}

// commit commits everything in the project, if anything changed.
func (m *machine) commit(root, message string) error {
	if out, err := m.run(root, "", "git", "add", "-A"); err != nil {
		return fmt.Errorf("git add: %w: %s", err, out)
	}
	if _, err := m.run(root, "", "git", "diff", "--cached", "--quiet"); err == nil {
		return nil
	}
	if out, err := m.run(root, "", "git", "commit", "-qm", message); err != nil {
		return fmt.Errorf("git commit: %w: %s", err, out)
	}
	return nil
}

// failure is err with the last lines of what the command printed.
func failure(out string, err error) error {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return errors.Join(err, errors.New(strings.Join(lines[max(0, len(lines)-15):], "\n")))
}
