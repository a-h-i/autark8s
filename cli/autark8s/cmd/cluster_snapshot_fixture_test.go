// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
	etcdsnapshot "go.etcd.io/etcd/etcdutl/v3/snapshot"
	"go.etcd.io/etcd/server/v3/lease"
	"go.etcd.io/etcd/server/v3/storage/backend"
	"go.etcd.io/etcd/server/v3/storage/mvcc"
	"go.uber.org/zap"
	"go.yaml.in/yaml/v4"
	"golang.org/x/crypto/nacl/secretbox"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

const (
	secretPrefix = "k8s:enc:secretbox:v1:key2:"
	secretValue  = "correct-horse-battery-staple"
)

// etcdState is what a snapshot of these tests holds.
type etcdState struct {
	// cluster and id are those in Cilium's ConfigMap.
	cluster, id string
	// key encrypts the one Secret; without a key there is no Secret.
	key []byte
	// plainSecret stores the Secret as an API server without encryption does.
	plainSecret bool
	revision    int64
}

// message is the protobuf message of the fields, each a string or the bytes of a message.
func message(fields ...any) []byte {
	var out []byte
	for i := 0; i < len(fields); i += 2 {
		out = protowire.AppendTag(out, protowire.Number(fields[i].(int)), protowire.BytesType)
		switch value := fields[i+1].(type) {
		case string:
			out = protowire.AppendString(out, value)
		case []byte:
			out = protowire.AppendBytes(out, value)
		}
	}
	return out
}

// kubeObject is a v1 object with data as Kubernetes stores it: its magic, and the object in a runtime.Unknown.
func kubeObject(kind, namespace, name string, data ...string) []byte {
	object := message(1, message(1, name, 2, "", 3, namespace, 4, "", 5, "", 6, ""))
	for i := 0; i < len(data); i += 2 {
		object = append(object, message(2, message(1, data[i], 2, data[i+1]))...)
	}
	return append([]byte("k8s\x00"), message(1, message(1, "v1", 2, kind), 2, object, 3, "", 4, "")...)
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	out := make([]byte, n)
	if _, err := rand.Read(out); err != nil {
		t.Fatal(err)
	}
	return out
}

// sealed is the value as an API server with secretbox stores it.
func sealed(t *testing.T, key, value []byte) []byte {
	t.Helper()
	nonce := [24]byte(randomBytes(t, 24))
	return secretbox.Seal(append([]byte(secretPrefix), nonce[:]...), value, &nonce, (*[32]byte)(key))
}

// etcdDatabase is etcd's own database file with the state, as etcd's storage writes it.
func etcdDatabase(t *testing.T, state etcdState) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "db")
	config := backend.DefaultBackendConfig(zap.NewNop())
	config.Path = path
	b := backend.New(config)
	store := mvcc.New(zap.NewNop(), b, &lease.FakeLessor{}, mvcc.StoreConfig{})
	put := func(key string, value []byte) { store.Put([]byte(key), value, lease.NoLease) }
	put("/registry/configmaps/default/filler", kubeObject("ConfigMap", "default", "filler", "random", base64.StdEncoding.EncodeToString(randomBytes(t, 300_000))))
	if state.cluster != "" {
		put("/registry/configmaps/kube-system/cilium-config", kubeObject("ConfigMap", "kube-system", "cilium-config",
			"cluster-id", state.id, "cluster-name", state.cluster, "ipv4-native-routing-cidr", "10.0.0.0/8"))
	}
	secret := kubeObject("Secret", "kube-system", "bootstrap", "password", secretValue)
	switch {
	case state.plainSecret:
		put(secretKey, secret)
	case state.key != nil:
		put(secretKey, sealed(t, state.key, secret))
	}
	for store.Rev() < state.revision {
		put("/registry/leases/kube-system/holder", []byte("k8s\x00"))
	}
	store.Commit()
	var out bytes.Buffer
	snapshot := b.Snapshot()
	if _, err := snapshot.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	for _, closing := range []io.Closer{snapshot, store, b} {
		if err := closing.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

// etcdSnapshot is a snapshot of the state as etcd sends it: the database, then its SHA-256.
func etcdSnapshot(t *testing.T, state etcdState) []byte {
	t.Helper()
	database := etcdDatabase(t, state)
	sum := sha256.Sum256(database)
	return append(database, sum[:]...)
}

// flipped is raw with one byte changed.
func flipped(raw []byte, at int) []byte {
	out := slices.Clone(raw)
	out[at] ^= 0x01
	return out
}

// encryptedFor is the snapshot as talos-backup uploads it: compressed with zstd, then encrypted with age.
func encryptedFor(t *testing.T, snapshot []byte, to ...age.Recipient) []byte {
	t.Helper()
	var out bytes.Buffer
	encrypting, err := age.Encrypt(&out, to...)
	if err != nil {
		t.Fatal(err)
	}
	compressing, err := zstd.NewWriter(encrypting)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := compressing.Write(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(compressing.Close(), encrypting.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// openedWith is the snapshot in the encrypted file, opened with one identity.
func openedWith(t *testing.T, file []byte, identity age.Identity) []byte {
	t.Helper()
	compressed, err := age.Decrypt(bytes.NewReader(file), identity)
	if err != nil {
		t.Fatalf("the key does not open the file: %v", err)
	}
	reader, err := zstd.NewReader(compressed)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// keyHolder is an admin's throwaway age key.
type keyHolder struct {
	identity interface {
		age.Identity
		fmt.Stringer
	}
	recipient interface {
		age.Recipient
		fmt.Stringer
	}
}

func classicAdmin(t *testing.T) keyHolder {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return keyHolder{id, id.Recipient()}
}

func postQuantumAdmin(t *testing.T) keyHolder {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return keyHolder{id, id.Recipient()}
}

// The control planes of small, by name, and their addresses.
var (
	planes  = []string{"small-cp-1", "small-cp-2", "small-cp-3"}
	planeIP = map[string]string{"small-cp-1": "10.32.1.10", "small-cp-2": "10.32.1.12", "small-cp-3": "10.32.1.13"}
)

// snapshotProject is a project with the cluster small, two admins, and the first one's age key as the person's own. The person
// is in the folder here, outside the project. The cluster's answers are in answers, a folder for each control plane.
type snapshotProject struct {
	root, here, temp, runtime, answers string
	admins                             []keyHolder
	// key is the encryption key in small's Talos secrets.
	key []byte
	// saved is the snapshot each control plane gives, which differs from the others'.
	saved map[string][]byte
}

func newSnapshotProject(t *testing.T) snapshotProject {
	t.Helper()
	return newSnapshotProjectOf(t, classicAdmin(t), classicAdmin(t))
}

func newSnapshotProjectOf(t *testing.T, admins ...keyHolder) snapshotProject {
	t.Helper()
	needTools(t)
	p := snapshotProject{root: t.TempDir(), here: t.TempDir(), temp: t.TempDir(), answers: t.TempDir(), admins: admins, saved: map[string][]byte{}}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	for _, name := range []string{"SOPS_AGE_KEY", "SOPS_AGE_KEY_CMD", "SOPS_AGE_SSH_PRIVATE_KEY_FILE", "TALOSCONFIG", "KUBECONFIG"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	p.runtime = tooltest.RuntimeDir(t)
	p.useKey(t, admins[0])

	node := func(name, host, octet string) string {
		return "      " + name + ": { host: " + host + ", storage_pool: vms, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, system_disk_gib: 10, ip_last_octet: " + octet + " }\n"
	}
	writeFile(t, filepath.Join(p.root, "topology/clusters/small.yaml"),
		"name: small\nid: 1\napi_hostname: api.small.example.com\nkubernetes_version: v1.37.4\nhosts: [a, b, c]\nrequirements: { data: internal }\ntalos_version: v1.15.0\nextensions: []\nnode_pools:\n"+
			"  controlplane:\n    role: controlplane\n    nodes:\n"+node("small-cp-1", "a", "10")+node("small-cp-2", "b", "12")+node("small-cp-3", "c", "13")+
			"  workers:\n    role: worker\n    nodes:\n"+node("small-worker-1", "a", "11"))
	settings, recipients := "repo: { url: \"ssh://git@github.com/o/p\" }\nadmins:\n", []string{}
	for i, a := range admins {
		settings += fmt.Sprintf("  admin-%d:\n    age_key: %s\n", i+1, a.recipient)
		recipients = append(recipients, a.recipient.String())
	}
	writeFile(t, filepath.Join(p.root, "autark8s.yaml"), settings)
	writeFile(t, filepath.Join(p.root, ".sops.yaml"), "creation_rules:\n  - age: "+strings.Join(recipients, ",")+"\n")

	bundle, err := secrets.TalosSecrets(t.Context(), tooltest.Env(t, p.root), "v1.15.0")
	if err != nil {
		t.Fatal(err)
	}
	var talos struct {
		Secrets struct {
			SecretboxEncryptionSecret string `yaml:"secretboxencryptionsecret"`
		}
	}
	if err := yaml.Unmarshal(bundle, &talos); err != nil {
		t.Fatal(err)
	}
	p.key, err = base64.StdEncoding.DecodeString(talos.Secrets.SecretboxEncryptionSecret)
	if err != nil || len(p.key) != 32 {
		t.Fatalf("the Talos secrets have an encryption key of %d bytes: %v", len(p.key), err)
	}
	encrypted, err := secrets.Encrypt(t.Context(), tooltest.Env(t, p.root), "talos/small/secrets.sops.yaml", bundle)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(p.root, "talos/small/secrets.sops.yaml"), string(encrypted))

	p.stubTools(t)
	for i, name := range planes {
		p.saved[name] = p.snapshot(t, int64(100*(i+1)))
		writeFile(t, filepath.Join(p.answers, planeIP[name], "snapshot"), string(p.saved[name]))
		p.plane(t, name, "healthy")
	}
	p.savesWell(t)
	p.recovers(t, "healthy")
	p.clock(t, time.Now())
	t.Setenv("TMPDIR", p.temp)
	t.Chdir(p.here)
	return p
}

// useKey makes the admin's age key the only one the person has.
func (p snapshotProject) useKey(t *testing.T, a keyHolder) {
	t.Helper()
	keys := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(keys, []byte("# a throwaway key\n"+a.identity.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY_FILE", keys)
}

// snapshot is a whole snapshot of small at the revision.
func (p snapshotProject) snapshot(t *testing.T, revision int64) []byte {
	t.Helper()
	return etcdSnapshot(t, etcdState{cluster: "small", id: "1", key: p.key, revision: revision})
}

// encrypted is the snapshot encrypted for every admin.
func (p snapshotProject) encrypted(t *testing.T, snapshot []byte) []byte {
	t.Helper()
	var to []age.Recipient
	for _, a := range p.admins {
		to = append(to, a.recipient)
	}
	return encryptedFor(t, snapshot, to...)
}

// plane says how a control plane's etcd is: healthy, no-leader, crashing, or waits, which is without data; or how the node is:
// installing, starting, preparing, talos-1.14, unclear, which waits but can't say so of its service, gone, which is refused at once, or
// silent, which never answers.
func (p snapshotProject) plane(t *testing.T, name, state string) {
	t.Helper()
	writeFile(t, filepath.Join(p.answers, planeIP[name], "state"), state)
}

func (p snapshotProject) allPlanes(t *testing.T, state string) {
	t.Helper()
	for _, name := range planes {
		p.plane(t, name, state)
	}
}

// saves makes `talosctl etcd snapshot` run the script, with $path as the file asked for and $dir as the node's answers.
func (p snapshotProject) saves(t *testing.T, script string) {
	t.Helper()
	writeFile(t, filepath.Join(p.answers, "saves"), script)
}

// savesWell answers as talosctl does when all goes well: it writes <path>.part and renames it.
func (p snapshotProject) savesWell(t *testing.T) {
	t.Helper()
	p.saves(t, `cp "$dir/snapshot" "$path.part" && mv "$path.part" "$path" || exit 1
echo "etcd snapshot saved to \"$path\" ($(wc -c <"$path") bytes)"
echo "snapshot info: hash 0a1b2c3d, revision 100, total keys 4, total size 400"
`)
}

// recovers says what `talosctl bootstrap` comes to: healthy, refused, crashing, lost, where the connection breaks, or hangs.
func (p snapshotProject) recovers(t *testing.T, outcome string) {
	t.Helper()
	writeFile(t, filepath.Join(p.answers, "outcome"), outcome)
}

// clock sets the time of every node. The time server it asks is two seconds ahead.
func (p snapshotProject) clock(t *testing.T, at time.Time) {
	t.Helper()
	writeFile(t, filepath.Join(p.answers, "clock"), fmt.Sprintf("%s   %s", at.UTC().Round(0), at.UTC().Round(0).Add(2*time.Second)))
}

// calls are the runs of talosctl and kubectl, each its arguments.
func (p snapshotProject) calls(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(p.answers, "calls"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(raw)
}

// stubTools puts first on PATH a kubectl that reaches nothing, and a talosctl that answers for the control planes: `etcd status`,
// `etcd members`, `etcd snapshot`, `service etcd`, `time`, `version`, `bootstrap`, and `get` of services, machinestatus and
// etcdmembershipstatus, as a table or YAML. 127.0.0.1 is the API proxy, which gives each connection the next one.
func (p snapshotProject) stubTools(t *testing.T) {
	t.Helper()
	for _, name := range []string{"talosctl-get-services.yaml", "talosctl-get-services-unhealthy.yaml", "talosctl-get-services-without-etcd.yaml"} {
		writeFile(t, filepath.Join(p.answers, name), testdata(t, name))
	}
	stubTool(t, "kubectl", "#!/bin/sh\necho \"kubectl $*\" >>'"+p.answers+"/calls'\necho 'connection refused' >&2\nexit 1\n")
	stubTool(t, "talosctl", `#!/bin/sh
umask 077
answers='`+p.answers+`'
echo "talosctl $*" >>"$answers/calls"
takes= nodes= words= config=$TALOSCONFIG path= output=table recover=
for arg; do
	case $takes in
	nodes) nodes="$nodes,$arg" takes= && continue ;;
	config) config=$arg takes= && continue ;;
	output) output=$arg takes= && continue ;;
	recover) recover=$arg takes= && continue ;;
	other) takes= && continue ;;
	esac
	case $arg in
	--nodes=* | -n=*) nodes="$nodes,${arg#*=}" ;;
	--nodes | -n) takes=nodes ;;
	--talosconfig=*) config=${arg#*=} ;;
	--talosconfig) takes=config ;;
	--output=* | -o=*) output=${arg#*=} ;;
	--output | -o) takes=output ;;
	--recover-from=*) recover=${arg#*=} ;;
	--recover-from) takes=recover ;;
	--endpoints | -e | --context | --cluster | -c | --namespace) takes=other ;;
	-*) ;;
	*) words="$words $arg" path=$arg ;;
	esac
done
[ -r "$config" ] || { echo 'failed to open config file' >&2; exit 1; }
[ -n "$nodes" ] || nodes=$(grep -A1 'nodes:' "$config" | tail -n 1 | tr -d ' -')
nodes=$(echo "$nodes" | tr ',' ' ')
case $words in
' etcd status') echo 'NODE         MEMBER             DB SIZE   IN USE            LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS' ;;
' etcd members') echo 'NODE         ID                 HOSTNAME     PEER URLS                 CLIENT URLS               LEARNER' ;;
' etcd snapshot '*) set -- $nodes; [ $# = 1 ] || { echo 'command "etcd snapshot" is not supported with multiple nodes' >&2; exit 1; } ;;
' bootstrap') set -- $nodes; [ $# = 1 ] || { echo 'command "bootstrap" is not supported with multiple nodes' >&2; exit 1; } ;;
' service etcd' | ' service etcd status') ;;
' time') echo 'NODE         NTP-SERVER            NODE-TIME                                 NTP-SERVER-TIME' ;;
' version') printf 'Client:\n\tTag:         v1.15.0\nServer:\n' ;;
' get services'*) ;;
' get etcdmembershipstatus'* | ' get machinestatus'*)
	case $output in table | yaml) ;; *) echo "the talosctl of these tests does not write $output" >&2; exit 1 ;; esac
	;;
*) echo "the talosctl of these tests does not answer:$words" >&2; exit 1 ;;
esac
# resource <type> <id> <namespace> <version> <spec>: one resource as talosctl prints it in YAML.
resource() { printf 'node: %s\nmetadata:\n  namespace: %s\n  type: %s\n  id: %s\n  version: %s\n  phase: running\nspec:\n%s\n' "$node" "$3" "$1" "$2" "$4" "$5"; }
noMembers='error getting etcd member list: context deadline exceeded'
refusal='failed to recover etcd from the snapshot: expected sha256 [1 2 3], got [4 5 6]'
failed=0
for node in $nodes; do
	reached=$node
	if [ "$node" = 127.0.0.1 ]; then
		echo >>"$answers/connections"
		case $(($(wc -l <"$answers/connections") % 3)) in 1) reached=10.32.1.12 ;; 2) reached=10.32.1.13 ;; 0) reached=10.32.1.10 ;; esac
	fi
	dir=$answers/$reached
	# A bootstrap is taken at once and done later: the first three answers after it are the old ones.
	if [ -e "$dir/next" ]; then
		echo >>"$dir/asked"
		if [ "$(wc -l <"$dir/asked")" -gt 3 ]; then
			[ "$(cat "$dir/next")" != healthy ] || for other in "$answers"/10.*; do [ "$(cat "$other/state")" != waits ] || printf healthy >"$other/state"; done
			mv "$dir/next" "$dir/state"
			rm "$dir/asked"
		fi
	fi
	state=$(cat "$dir/state" 2>/dev/null) || state=gone
	case $state in
	silent) exec sleep 300 ;;
	gone)
		echo "error from node $node: rpc error: code = Unavailable desc = connection error: desc = \"transport: Error while dialing: dial tcp $reached:50000: connect: no route to host\"" >&2
		failed=1
		continue
		;;
	esac
	case $reached in 10.32.1.10) member=5d0d12a43b2d2c28 ;; 10.32.1.12) member=6bc3afb201090fb6 ;; *) member=ebdf4a9814402e31 ;; esac
	stage=running phase=member version=5 talos=v1.15.0 why=
	case $state in
	waits | unclear) phase=joining version=3 why="$noMembers" ;;
	refused) phase=joining version=7 why="$refusal; $noMembers" ;;
	installing) stage=installing phase=joining version=3 why="$noMembers" ;;
	starting) stage=booting phase= ;;
	preparing) phase=preparing version=1 ;;
	talos-1.14) talos=v1.14.9 ;;
	esac
	leader=ebdf4a9814402e31 error= services=talosctl-get-services.yaml
	[ "$state" != no-leader ] || leader=0000000000000000 error='etcdserver: no leader' services=talosctl-get-services-unhealthy.yaml
	case $state in
	healthy | no-leader) ;;
	*)
		services=talosctl-get-services-without-etcd.yaml
		case $words in ' etcd '*)
			echo "error from node $node: rpc error: code = Unavailable desc = connection error: desc = \"transport: Error while dialing: dial tcp 127.0.0.1:2379: connect: connection refused\"" >&2
			failed=1
			continue
			;;
		esac
		;;
	esac
	case $words in
	' etcd status') echo "$node   $member   40 MB     40 MB (100.00%)   $leader   5489         3           5489                 false     3.7.4      3.7.0     $error" ;;
	' etcd members')
		echo "$node   5d0d12a43b2d2c28   small-cp-1   https://10.32.1.10:2380   https://10.32.1.10:2379   false"
		echo "$node   6bc3afb201090fb6   small-cp-2   https://10.32.1.12:2380   https://10.32.1.12:2379   false"
		echo "$node   ebdf4a9814402e31   small-cp-3   https://10.32.1.13:2380   https://10.32.1.13:2379   false"
		;;
	' get services'*) cat "$answers/$services" ;;
	' get machinestatus'*)
		ready=false
		[ "$state" != healthy ] || ready=true
		if [ $output = yaml ]; then
			resource MachineStatuses.runtime.talos.dev machine runtime 14 "$(printf '  stage: %s\n  status:\n    ready: %s\n    unmetConditions: []' "$stage" "$ready")"
		else
			printf 'NODE         NAMESPACE   TYPE            ID        VERSION   STAGE     READY\n%s   runtime     MachineStatus   machine   14        %s   %s\n' "$node" "$stage" "$ready"
		fi
		;;
	' get etcdmembershipstatus'*)
		if [ "$state" = talos-1.14 ]; then
			echo 'error: resource type "etcdmembershipstatus" is not registered' >&2
			failed=1
			continue
		fi
		id=
		[ $phase = member ] && id=$member
		if [ $output = yaml ]; then
			[ -z "$phase" ] || resource EtcdMembershipStatuses.etcd.talos.dev etcd etcd $version "$(printf '  phase: %s' "$phase")${id:+$(printf '\n  memberID: %s' "$id")}${why:+$(printf "\n  error: '%s'" "$why")}"
		else
			echo 'NODE         NAMESPACE   TYPE                   ID     VERSION   PHASE     MEMBER ID          ERROR'
			[ -z "$phase" ] || printf '%s   etcd        EtcdMembershipStatus   etcd   %s         %-7s   %-16s   %s\n' "$node" $version $phase "$id" "$why"
		fi
		;;
	' service etcd'*)
		event="Health check successful" health=OK is=Running
		case $state in
		healthy) ;;
		no-leader) event='Health check failed: etcdserver: no leader' health=Fail ;;
		crashing) event='Error running Containerd(etcd), going to restart forever: task "etcd" failed: exit code 2' health='?' is=Waiting ;;
		unclear)
			echo "error from node $node: rpc error: code = DeadlineExceeded desc = context deadline exceeded" >&2
			failed=1
			continue
			;;
		talos-1.14) event='Running pre state' health='?' is=Preparing ;;
		*)
			echo 'service "etcd" is not registered on any nodes' >&2
			failed=1
			continue
			;;
		esac
		printf 'NODE     %s\nID       etcd\nSTATE    %s\nHEALTH   %s\nEVENTS   [%s]: %s (3s ago)\n' "$node" "$is" "$health" "$is" "$event"
		;;
	' time') echo "$node   time.cloudflare.com   $(cat "$answers/clock")" ;;
	' version') printf '\tNODE:        %s\n\tTag:         %s\n\tOS/Arch:     linux/amd64\n\tEnabled:     RBAC\n' "$node" $talos ;;
	' bootstrap')
		echo "$reached" >>"$answers/bootstrapped"
		if [ -n "$recover" ]; then
			[ -r "$recover" ] || { echo "open $recover: no such file or directory" >&2; exit 1; }
			ls -ld "$(dirname "$recover")" >"$answers/folder"
			echo "recovering from snapshot \"$recover\": hash 0a1b2c3d, revision 100, total keys 4, total size 400"
			cp "$recover" "$answers/sent"
		fi
		outcome=$(cat "$answers/outcome")
		[ -n "$recover" ] || outcome=empty
		case $state/$outcome in
		*/hangs) : >"$answers/hanging" && exec sleep 60 ;;
		waits/lost | refused/lost)
			printf gone >"$dir/state"
			echo 'error executing bootstrap: rpc error: code = Unavailable desc = error reading from server: EOF' >&2
			exit 1
			;;
		waits/* | refused/*) printf %s "$outcome" >"$dir/next" ;;
		installing/* | starting/*) echo 'error executing bootstrap: rpc error: code = FailedPrecondition desc = bootstrap is not available yet' >&2; exit 1 ;;
		preparing/*) echo 'error executing bootstrap: rpc error: code = FailedPrecondition desc = etcd is not ready yet' >&2; exit 1 ;;
		*) echo 'error executing bootstrap: rpc error: code = AlreadyExists desc = etcd data directory is not empty' >&2; exit 1 ;;
		esac
		;;
	*) . "$answers/saves" ;;
	esac
done
exit $failed
`)
}

// command runs `autark8s cluster snapshot` with args on the project, and returns what a person reads: the output, and the error.
func (p snapshotProject) command(t *testing.T, args ...string) (said string, err error) {
	t.Helper()
	return p.answered(t.Context(), t, noTerminal(), args...)
}

// answered is command with an input of its own.
func (p snapshotProject) answered(ctx context.Context, t *testing.T, in io.Reader, args ...string) (said string, err error) {
	t.Helper()
	if err := UnknownSubcommand(NewWith("test", func(string) release.Verifier { return fakeVerifier{} }), p.line(args[0])); err != nil {
		t.Fatalf("autark8s cluster snapshot %s: %v", args[0], err)
	}
	args = p.line(args...)
	out, err := runContext(ctx, in, args...)
	if err != nil {
		out += err.Error()
	}
	return withoutFolders(t, out), err
}

// withoutFolders takes the test's folders out of what a command said: their names hold the test's, whose words are looked for.
func withoutFolders(t *testing.T, said string) string {
	t.Helper()
	return strings.ReplaceAll(said, filepath.Dir(t.TempDir()), "TEMP")
}

func (p snapshotProject) line(args ...string) []string {
	return append([]string{"--project", p.root, "cluster", "snapshot"}, args...)
}

// process is the same command as a process of its own, in a folder of its own. builtCLI has to be called before the project is made.
func (p snapshotProject) process(ctx context.Context, t *testing.T, args ...string) (cmd *exec.Cmd, here string, said *bytes.Buffer) {
	t.Helper()
	cmd, here, said = exec.CommandContext(ctx, builtCLI(t), p.line(args...)...), filepath.Join(p.here, fmt.Sprint(time.Now().UnixNano())), &bytes.Buffer{}
	if err := os.Mkdir(here, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd.Dir, cmd.Stdout, cmd.Stderr = here, said, said
	// A tool that outlives the command must not hold the test.
	cmd.WaitDelay = time.Second
	return cmd, here, said
}

// interrupted runs the command as a process, sends it the signal once the file reached is there, and holds that it fails.
func (p snapshotProject) interrupted(t *testing.T, signal syscall.Signal, reached string, args ...string) (here, said string) {
	t.Helper()
	cmd, here, out := p.process(t.Context(), t, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	for there := false; !there; {
		select {
		case <-ended:
			t.Fatalf("%s ended before it got to where it is interrupted:\n%s", args[0], out)
		case <-time.After(10 * time.Millisecond):
			_, err := os.Stat(reached)
			there = err == nil
		}
	}
	// A terminal's signals reach every process of the group, and a kill reaches one.
	target := -cmd.Process.Pid
	if signal == syscall.SIGTERM {
		target = cmd.Process.Pid
	}
	if err := syscall.Kill(target, signal); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err == nil {
		t.Errorf("an interrupted %s succeeded", args[0])
	}
	return here, withoutFolders(t, out.String())
}

// files are the regular files in the folders, by path.
func files(t *testing.T, folders ...string) map[string][]byte {
	t.Helper()
	found := map[string][]byte{}
	for _, folder := range folders {
		if err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() {
				return err
			}
			found[path], err = os.ReadFile(path)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return found
}

// isSnapshot says whether the file is a snapshot or a part of one: etcd's database, or it compressed or encrypted.
func isSnapshot(raw []byte) bool {
	const boltMagic = "\xed\xda\x0c\xed"
	return len(raw) >= 20 && string(raw[16:20]) == boltMagic ||
		bytes.HasPrefix(raw, []byte("\x28\xb5\x2f\xfd")) || bytes.HasPrefix(raw, []byte("age-encryption.org/"))
}

// leavesNoCopy fails the test for each snapshot in the folders a command works in, but the person's own.
func (p snapshotProject) leavesNoCopy(t *testing.T) {
	t.Helper()
	for path, raw := range files(t, p.temp, p.runtime, p.root) {
		if isSnapshot(raw) {
			t.Errorf("a copy of the snapshot is left at %s", path)
		}
	}
}

// folderHolds fails the test when the folder holds other files than those named.
func folderHolds(t *testing.T, folder string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s holds %q, want %q", folder, got, want)
	}
}

// saysOneOf fails the test when what a person reads has none of the words.
func saysOneOf(t *testing.T, said string, words ...string) {
	t.Helper()
	if !mentions(said, words...) {
		t.Errorf("it says none of %q:\n%s", words, said)
	}
}

func mentions(said string, words ...string) bool {
	return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(strings.ToLower(said), strings.ToLower(word)) })
}

// etcdOf is etcd's storage on a copy of the database file.
func etcdOf(t *testing.T, database []byte) mvcc.KV {
	t.Helper()
	config := backend.DefaultBackendConfig(zap.NewNop())
	config.Path = filepath.Join(t.TempDir(), "db")
	writeFile(t, config.Path, string(database))
	b := backend.New(config)
	store := mvcc.New(zap.NewNop(), b, &lease.FakeLessor{}, mvcc.StoreConfig{})
	t.Cleanup(func() { store.Close(); b.Close() })
	return store
}

const secretKey = "/registry/secrets/kube-system/bootstrap"

// secretIn is the stored value of the Secret in etcd's database file.
func secretIn(t *testing.T, database []byte) []byte {
	t.Helper()
	return storedSecret(t, etcdOf(t, database))
}

func storedSecret(t *testing.T, store mvcc.KV) []byte {
	t.Helper()
	found, err := store.Range(t.Context(), []byte(secretKey), nil, mvcc.RangeOptions{})
	if err != nil || len(found.KVs) != 1 {
		t.Fatalf("the database has %d such Secrets: %v", len(found.KVs), err)
	}
	return found.KVs[0].Value
}

// etcdRestores restores the snapshot as Talos does, its SHA-256 checked, and returns the path of the snapshot and of etcd's new database.
func etcdRestores(t *testing.T, raw []byte) (path, database string, err error) {
	t.Helper()
	dir := t.TempDir()
	path = filepath.Join(dir, "etcd.snapshot")
	writeFile(t, path, string(raw))
	err = etcdsnapshot.NewV3(zap.NewNop()).Restore(etcdsnapshot.RestoreConfig{SnapshotPath: path, Name: "a", OutputDataDir: filepath.Join(dir, "data"),
		PeerURLs: []string{"http://127.0.0.1:2380"}, InitialCluster: "a=http://127.0.0.1:2380", InitialClusterToken: "test"})
	return path, filepath.Join(dir, "data/member/snap/db"), err
}

func TestTheSnapshotsOfTheseTestsAreOnesEtcdRestores(t *testing.T) {
	restore := func(raw []byte) (etcdsnapshot.Status, error) {
		path, _, err := etcdRestores(t, raw)
		if err != nil {
			return etcdsnapshot.Status{}, err
		}
		return etcdsnapshot.NewV3(zap.NewNop()).Status(path)
	}
	raw := etcdSnapshot(t, etcdState{cluster: "small", id: "1", key: randomBytes(t, 32), revision: 4711})
	status, err := restore(raw)
	if err != nil {
		t.Fatal(err)
	}
	if status.Revision != 4711 || status.TotalKey != 4 {
		t.Errorf("etcdutl reads %+v", status)
	}
	if _, err := restore(flipped(raw, len(raw)/2)); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Errorf("etcd takes a snapshot with a changed byte: %v", err)
	}
	if _, err := restore(raw[:len(raw)-sha256.Size]); err == nil || !strings.Contains(err.Error(), "hash") {
		t.Errorf("etcd takes its own database file: %v", err)
	}
}

func TestOnlyTheClustersKeyOpensTheSecretOfTheseTests(t *testing.T) {
	p := newSnapshotProject(t)
	stored := secretIn(t, p.saved["small-cp-1"][:len(p.saved["small-cp-1"])-sha256.Size])
	box, ok := bytes.CutPrefix(stored, []byte(secretPrefix))
	if !ok {
		t.Fatalf("the Secret starts with %q", stored[:len(secretPrefix)])
	}
	opened, ok := secretbox.Open(nil, box[24:], (*[24]byte)(box[:24]), (*[32]byte)(p.key))
	if !ok || !bytes.Contains(opened, []byte(secretValue)) {
		t.Error("the key in the Talos secrets does not open the Secret")
	}
	if _, ok := secretbox.Open(nil, box[24:], (*[24]byte)(box[:24]), (*[32]byte)(randomBytes(t, 32))); ok {
		t.Error("another key opens the Secret")
	}
}

func TestTheTalosctlOfTheseTestsAnswersForEachControlPlane(t *testing.T) {
	p := newSnapshotProject(t)
	config := filepath.Join(p.here, "talosconfig")
	writeFile(t, config, "contexts:\n  small:\n    nodes:\n      - 10.32.1.10\n")
	talosctl := func(args ...string) (string, error) {
		out, err := exec.Command("talosctl", append([]string{"--talosconfig", config}, args...)...).CombinedOutput()
		return string(out), err
	}
	p.plane(t, "small-cp-1", "no-leader")
	p.plane(t, "small-cp-3", "gone")
	if out, err := talosctl("-n", "10.32.1.12", "etcd", "status"); err != nil || !strings.Contains(out, "ebdf4a9814402e31") {
		t.Errorf("a healthy one: %v\n%s", err, out)
	}
	if out, err := talosctl("etcd", "status"); err != nil || !strings.Contains(out, "0000000000000000") || !strings.Contains(out, "etcdserver: no leader") {
		t.Errorf("the config's node, without a leader: %v\n%s", err, out)
	}
	if out, err := talosctl("--nodes", "10.32.1.12,10.32.1.13", "etcd", "status"); err == nil || !strings.Contains(out, "error from node 10.32.1.13") || !strings.Contains(out, "6bc3afb201090fb6") {
		t.Errorf("one of two gone: %v\n%s", err, out)
	}
	saved := filepath.Join(p.here, "a folder.snap")
	if out, err := talosctl("etcd", "snapshot", saved, "--nodes=10.32.1.12"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	raw, err := os.ReadFile(saved)
	if err != nil || !bytes.Equal(raw, p.saved["small-cp-2"]) {
		t.Errorf("it saved another node's snapshot, %v", err)
	}
	for name, raw := range map[string][]byte{"plain": raw, "half": raw[:len(raw)/2], "encrypted": p.encrypted(t, raw)} {
		if !isSnapshot(raw) {
			t.Errorf("a snapshot that is %s is not seen as one", name)
		}
	}
}

func TestTheTalosctlOfTheseTestsTakesABootstrapAsTalosDoes(t *testing.T) {
	p := newSnapshotProject(t)
	config, file := filepath.Join(p.here, "talosconfig"), place(t, "etcd.snapshot", p.saved["small-cp-1"])
	writeFile(t, config, "contexts:\n  small:\n    nodes:\n      - 10.32.1.10\n")
	talosctl := func(args ...string) string {
		out, _ := exec.Command("talosctl", append([]string{"--talosconfig", config}, args...)...).CombinedOutput()
		return string(out)
	}
	p.allPlanes(t, "waits")
	membership := []string{"get", "etcdmembershipstatus"}
	contains(t, talosctl(membership...), "EtcdMembershipStatus", "joining")
	contains(t, talosctl("service", "etcd"), `service "etcd" is not registered on any nodes`)
	p.recovers(t, "refused")
	if err := exec.Command("talosctl", "--talosconfig", config, "bootstrap", "--recover-from="+file).Run(); err != nil {
		t.Errorf("it fails for a file that etcd refuses: %v", err)
	}
	if before := talosctl(membership...); strings.Contains(before, "sha256") {
		t.Errorf("etcd refuses the file at once:\n%s", before)
	}
	for range 3 {
		talosctl(membership...)
	}
	contains(t, talosctl(append(membership, "-o", "yaml")...), "phase: joining", "expected sha256")
	p.recovers(t, "healthy")
	talosctl("bootstrap", "--recover-from", file)
	contains(t, talosctl(membership...), "expected sha256")
	for range 3 {
		talosctl(membership...)
	}
	contains(t, talosctl(append(membership, "-o", "yaml")...), "phase: member", "memberID")
	contains(t, talosctl("service", "etcd", "-n", "10.32.1.13"), "Running", "OK")
}
