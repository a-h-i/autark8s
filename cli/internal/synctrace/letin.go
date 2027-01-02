// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package synctrace

import (
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/internal/clustersync"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/etcdtake"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// What may enter a trace is listed here: what is not on a list is replaced.
const (
	notShown = "(not shown)"
	leftOut  = " (what it quotes is left out)"
)

// arguments are the words that sync gives each tool.
var arguments = map[string][]string{
	"mise":    {"-C", "env", "--json"},
	"sops":    {"--config", "decrypt", "--extract", "--output-type", "json", "encrypt", "--filename-override", "--input-type", "yaml", "/dev/stdin", "set", "--value-stdin", "unset"},
	"findmnt": {"-no", "FSTYPE", "--target"},
	"talosctl": {"--talosconfig", "--nodes", "get", "machineconfig", "v1alpha1", "services", "--output", "yaml", "kubeconfig", "--force", "--merge=false",
		"upgrade-k8s", "--to", "--dry-run", "etcd", "status", "members", "snapshot"},
	"kubectl": {"--kubeconfig", "get", "nodes", "--output", "json", "crd", "logicalvolumes.topolvm.io", "--ignore-not-found", "-o", "name"},
	"tofu":    {"-chdir", "init", "-input=false", "-no-color", "plan", "-detailed-exitcode", "-out", "-json-into", "show", "-json", "apply"},
	// macOS has these for its RAM disk.
	"diskutil": {"image", "attach", "--noMount", "eject", "erasevolume", "HFS+"},
	"hdiutil":  {"info"},
	"df":       {"-P", "--"},
}

// fields are the names in an encrypted file that sync asks sops for.
var fields = []string{"certs", "os", "k8s", "crt", "key", "passphrase", "access_key_id", "secret_access_key", "data", "stringData", "username", "password"}

// ownFiles are the files that sync makes in its private folder.
var ownFiles = []string{"plan", "plan.log", "talosconfig", "talosconfig-etcd-backup", "kubeconfig", "snapshot"}

var (
	keyPath = regexp.MustCompile(`^(\["[^"\\]+"\])+$`)
	version = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-(alpha|beta|rc)\.\d+)?$`)
)

// command is the command as a trace has it.
func (t *Trace) command(name string, args []string) string {
	words, known := arguments[name], arguments[name] != nil
	if strings.HasPrefix(name, dns.Executable("")) {
		words, known = operations(), true
	}
	if !known {
		return "another tool, with arguments that are " + notShown
	}
	shown := []string{name}
	for _, arg := range args {
		flag, value, joined := strings.Cut(arg, "=")
		if joined && !slices.Contains(words, arg) && slices.Contains(words, flag) {
			shown = append(shown, flag+"="+t.value(value))
		} else if slices.Contains(words, arg) {
			shown = append(shown, arg)
		} else {
			shown = append(shown, t.value(arg))
		}
	}
	return strings.Join(shown, " ")
}

// operations are what a DNS driver can be asked for.
func operations() []string {
	var names []string
	for _, m := range adiv1.Driver_ServiceDesc.Methods {
		names = append(names, sdk.Operation(m.MethodName))
	}
	return names
}

// value is an argument that is an address, a version, a field's name or a path that may be shown.
func (t *Trace) value(arg string) string {
	if isAddress(arg) || version.MatchString(arg) {
		return arg
	}
	if keyPath.MatchString(arg) {
		names := strings.Split(strings.TrimSuffix(strings.TrimPrefix(arg, `["`), `"]`), `"]["`)
		if !slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(fields, n) }) {
			return arg
		}
		return notShown
	}
	return t.path(arg)
}

func isAddress(text string) bool {
	address, err := netip.ParseAddr(text)
	return err == nil && address.Zone() == ""
}

// path is a path in one of the project's folders, from its root, or the name of a file of sync's own.
func (t *Trace) path(file string) string {
	root := t.root
	if root == "" {
		return notShown
	}
	rel, prefix := file, ""
	if filepath.IsAbs(file) {
		var err error
		if rel, err = filepath.Rel(root, file); err != nil {
			return notShown
		}
		prefix = "<project>/"
	}
	if rel == "." {
		return "<project>"
	}
	if filepath.IsLocal(rel) && (prefix != "" || strings.Contains(rel, "/")) {
		if info, err := os.Stat(filepath.Join(root, filepath.Dir(rel))); err == nil && info.IsDir() {
			return prefix + filepath.ToSlash(rel)
		}
	}
	if name := path.Base(filepath.ToSlash(file)); prefix != "" && slices.Contains(ownFiles, name) {
		return "…/" + name
	}
	return notShown
}

// codes are the kinds of a driver's error.
var codes = []sdk.Code{sdk.Unsupported, sdk.InvalidArgument, sdk.Unauthenticated, sdk.PermissionDenied, sdk.NotFound, sdk.Conflict, sdk.Unavailable, sdk.Internal}

// Errors of plain packages say what we gave them and what they wrap. Those of ownWords are types of the CLI that quote nobody.
var (
	plain    = []string{"errors", "fmt", "context"}
	ownWords = []string{"topology", "yamledit"}
)

// foreign is the text of an error within another that others worded, and what the trace has in its place.
type foreign struct{ text, instead string }

// words are an error as sync shows it, without what others worded.
func (t *Trace) words(err error) string {
	text, others := err.Error(), t.foreign(err)
	// The longest comes first, so that none is replaced as the start of another.
	slices.SortStableFunc(others, func(a, b foreign) int { return len(b.text) - len(a.text) })
	var pairs []string
	for _, f := range others {
		if f.text == "" {
			continue
		}
		if !strings.Contains(text, f.text) {
			return "an error that quotes what others said, " + notShown
		}
		pairs = append(pairs, f.text, f.instead)
	}
	text = strings.NewReplacer(pairs...).Replace(text)
	if t.root != "" {
		text = strings.ReplaceAll(text, t.root, "<project>")
	}
	return text
}

func (t *Trace) foreign(err error) []foreign {
	switch e := err.(type) {
	case *tool.Quoted:
		return []foreign{{e.Error(), t.words(e.Err) + leftOut}}
	case *sdk.Error:
		if slices.Contains(codes, e.Code) {
			return []foreign{{e.Error(), string(e.Code) + leftOut}}
		}
		return []foreign{{e.Error(), "an unknown error" + leftOut}}
	case *fs.PathError:
		return []foreign{{e.Error(), e.Op + " " + t.path(e.Path) + ": " + t.words(e.Err)}}
	case *os.LinkError:
		return []foreign{{e.Error(), e.Op + ": " + t.words(e.Err)}}
	case *exec.Error:
		return []foreign{{e.Error(), t.words(e.Err)}}
	case *exec.ExitError, syscall.Errno, etcdtake.NoLeader:
		return nil
	}
	from := packageOf(err)
	if own, found := strings.CutPrefix(from, "github.com/a-h-i/autark8s/cli/internal/"); found && slices.Contains(ownWords, own) {
		return nil
	}
	if !slices.Contains(plain, from) {
		return []foreign{{err.Error(), fmt.Sprintf("an error %T, %s", err, notShown)}}
	}
	var within []error
	switch e := err.(type) {
	case interface{ Unwrap() error }:
		if inner := e.Unwrap(); inner != nil {
			within = []error{inner}
		}
	case interface{ Unwrap() []error }:
		within = e.Unwrap()
	}
	var found []foreign
	for _, inner := range within {
		found = append(found, t.foreign(inner)...)
	}
	return found
}

// packageOf is the package of the error's type.
func packageOf(err error) string {
	kind := reflect.TypeOf(err)
	if kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	return kind.PkgPath()
}

// known are the facts that a trace has.
func known(f clustersync.Facts) []string {
	lines := append([]string{"the file says Kubernetes " + f.File}, nodes(f)...)
	for _, n := range f.Silent {
		lines = append(lines, fmt.Sprintf("%s (%s) gave no version", n.Name, n.Address))
	}
	if f.Quorum.Lost() {
		lines = append(lines, "etcd has no quorum")
	} else if !f.Quorum.HasMajority() && len(f.Quorum.Problems) > 0 {
		lines = append(lines, "could not verify etcd quorum")
	}
	if f.Machines.NewCluster {
		lines = append(lines, "OpenTofu makes a new cluster")
	}
	for _, c := range []struct {
		does  string
		nodes []string
	}{{"makes", f.Machines.Made}, {"changes the config of", f.Machines.Changed}, {"finds no VM of", f.Machines.Lost}} {
		if len(c.nodes) > 0 {
			lines = append(lines, "OpenTofu "+c.does+" "+strings.Join(c.nodes, ", "))
		}
	}
	differ := []string{}
	for _, c := range []struct {
		part    string
		changes bool
	}{{"DNS", f.DNS}, {"files", f.Files}, {"OpenTofu's plan", f.VMs}} {
		if c.changes {
			differ = append(differ, c.part)
		}
	}
	if len(differ) == 0 {
		return append(lines, "nothing but the Kubernetes version can differ")
	}
	return append(lines, "has changes: "+strings.Join(differ, ", "))
}

// nodes are the versions that the nodes run.
func nodes(f clustersync.Facts) []string {
	var lines []string
	for _, n := range f.Nodes {
		line := n.Name + " runs kubelet " + n.Kubelet
		if n.APIServer != "" {
			line += fmt.Sprintf(", API server %s, controller manager %s, scheduler %s", n.APIServer, n.ControllerManager, n.Scheduler)
		}
		lines = append(lines, line)
	}
	return lines
}

// node is a node by the name that the cluster's file has for it, which is empty for another.
func node(name, address string) string {
	if name == "" {
		name = "a node that is not in the cluster's file"
	}
	if !isAddress(address) {
		address = notShown
	} else {
		address = "(" + address + ")"
	}
	return name + " " + address
}

// health is what a check of an upgrade read. What the tools printed for it enters as an address, a version, or a word of ours.
func (t *Trace) health(s upgrade.State) []string {
	var lines []string
	for _, c := range s.ControlPlanes {
		etcd := "not healthy"
		if c.Etcd.Err != nil {
			etcd = "not read: " + t.words(c.Etcd.Err)
		} else if c.Etcd.Healthy {
			etcd = "healthy"
		}
		lines = append(lines, "etcd on "+node(c.Name, c.Address)+": "+etcd)
	}
	if s.NodesErr != nil {
		lines = append(lines, "the nodes are not read: "+t.words(s.NodesErr))
	}
	for _, n := range s.Nodes {
		name, ready, kubelet := n.Name, "Ready", n.Kubelet
		if n.Unfiled {
			name = ""
		}
		if !n.Ready {
			ready = "not Ready"
		}
		if !version.MatchString(kubelet) {
			kubelet = notShown
		}
		lines = append(lines, node(name, n.Address)+": "+ready+", kubelet "+kubelet)
	}
	return lines
}

// finished is what an upgrade that stopped had finished on each node, of the components that an upgrade updates.
func finished(all []clustersync.Finished) []string {
	var lines []string
	for _, f := range all {
		var done []string
		for _, c := range f.Components {
			if !slices.Contains(upgrade.Components, c) {
				c = notShown
			}
			done = append(done, c)
		}
		if len(done) == 0 {
			done = []string{"nothing"}
		}
		lines = append(lines, node(f.Name, f.Address)+": "+strings.Join(done, ", "))
	}
	return lines
}
