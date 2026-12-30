// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const listKey = ".htpasswd"

// Passwords is what a person is told about the passwords of the writers to the project's own ingest; the zero value is nothing.
type Passwords struct {
	// Ingest is the ingest's cluster.
	Ingest string
	// Made are the users whose password the plan makes.
	Made []string
	// NoReceiver says the ingest's cluster has no LGTM yet.
	NoReceiver bool
	// List is the ingest's list of users, relative to the project's root.
	List string
	// NoList says the plan neither makes nor changes the list, for want of a writer, or of a key for the files in Unopened.
	NoList bool
	// Unopened are the files no key here opens: the list, or credentials whose lines are not compared.
	Unopened []string
	// ByHand are the clusters whose user is not their name; nothing of theirs is made or changed.
	ByHand []ByHand
}

// ByHand is a cluster and the user its credential has.
type ByHand struct {
	Cluster, User string
	// IsTenant says the user is a tenant of the ingest on its own account, which has a config.
	IsTenant bool
}

// Resent are the credentials that a new address of the ingest will be sent; the zero value is none.
type Resent struct {
	Address string
	// Files are relative to the project's root.
	Files []string
}

// ResentTo are the credentials the project has, for an ingest whose address is new.
func ResentTo(root string, ingest project.Ingest, address string) (Resent, error) {
	files, err := credentials(root, ingest)
	if err != nil || len(files) == 0 {
		return Resent{}, err
	}
	return Resent{Address: address, Files: files}, nil
}

// writer is a cluster that sends to the project's own ingest, or the hosts together.
type writer struct {
	user, file string
}

func clusterWriter(cluster string) writer {
	return writer{cluster, path.Join("kubernetes", cluster, "controllers", CredentialFile)}
}

var hostsWriter = writer{project.HostsUser, project.HostsSecrets}

func (w writer) isHosts() bool { return w == hostsWriter }

// passwords is the part of a plan that makes passwords and brings the ingest's list in line with them.
type passwords struct {
	missing []writer
	// list is the file of the ingest's list, or empty when the plan leaves it.
	list string
	// known are the passwords to bring in, by user.
	known map[string]string
	// receives says the ingest is to have LGTM, whatever its files say.
	receives bool
	// hostsByHand says a cluster has the hosts' name, so their line in the list is a person's.
	hostsByHand bool
}

// join takes in the passwords another plan makes, and its list unless there is one already.
func (w *passwords) join(other passwords) {
	for _, m := range other.missing {
		if !slices.Contains(w.missing, m) {
			w.missing = append(w.missing, m)
		}
	}
	if w.list == "" {
		w.list, w.known = other.list, other.known
	}
	w.hostsByHand = w.hostsByHand || other.hostsByHand
}

// lacksPassword says whether the writer's file is missing or holds no password, without decrypting it: sops leaves an empty value
// as it is.
func lacksPassword(root string, w writer) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(root, w.file))
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	if w.isHosts() {
		missing, err := project.LacksHostsPassword(raw)
		return missing, err
	}
	s, err := parseSecret(w.file, raw)
	return s.value("password") == "", err
}

// secretFile is a Kubernetes Secret's values: a key is under stringData, or under data in base64.
type secretFile struct {
	StringData map[string]string `yaml:"stringData"`
	Data       map[string]string `yaml:"data"`
}

func parseSecret(rel string, raw []byte) (secretFile, error) {
	var s secretFile
	return s, secrets.OneDocument(rel, raw, &s)
}

// value is the key's value as the file has it; Kubernetes takes stringData over data, empty or not.
func (s secretFile) value(key string) string {
	if v, there := s.StringData[key]; there {
		return v
	}
	return s.Data[key]
}

// field is the key's new value for the encrypted file that s was read from, in the block that has the key.
func (s secretFile) field(key, value string) secrets.Field {
	_, plain := s.StringData[key]
	if _, encoded := s.Data[key]; encoded && !plain {
		return secrets.Field{Key: []string{"data", key}, Value: base64.StdEncoding.EncodeToString([]byte(value))}
	}
	return secrets.Field{Key: []string{"stringData", key}, Value: value}
}

// unreadable adds the way out to the error of a file that is broken, and leaves that of a missing key.
func unreadable(rel string, err error) error {
	if err == nil || errors.Is(err, secrets.ErrNoKey) || errors.Is(err, exec.ErrNotFound) || errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf("%s can't be read, and not for want of a key: restore it from git, or delete it if it never held a value: %w", rel, err)
}

// openSecret decrypts the Secret at rel; values holds every key's value as the cluster has it.
func openSecret(ctx context.Context, env tool.Env, rel string) (s secretFile, values map[string]string, err error) {
	raw, err := secrets.Open(ctx, env, rel)
	if err != nil {
		return s, nil, unreadable(rel, err)
	}
	if s, err = parseSecret(rel, raw); err != nil {
		return s, nil, err
	}
	values = map[string]string{}
	for key, encoded := range s.Data {
		plain, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return s, nil, fmt.Errorf("%s: data.%s is not base64: correct it with `sops edit %s`", rel, key, rel)
		}
		values[key] = string(plain)
	}
	maps.Copy(values, s.StringData)
	return s, values, nil
}

// makePassword adds the writer's password to what the plan makes.
func (p *Plan) makePassword(w writer) {
	action := Update
	if !exists(filepath.Join(p.root, w.file)) {
		action = Create
	}
	p.passwords.missing = append(p.passwords.missing, w)
	p.Passwords.Made = append(p.Passwords.Made, w.user)
	p.Changes = append(p.Changes, Change{Path: w.file, Action: action, secret: true})
}

// WithIngestList adds to a cluster's plan what brings its user into the list of the project's own ingest, or every user when the
// cluster is the ingest. It refuses a password that has to go into a file no key here opens.
func (p *Plan) WithIngestList(ctx context.Context, env tool.Env) error {
	bring := p.sends
	if p.cluster == p.ingest.Cluster {
		var err error
		if bring, err = p.writers(); err != nil {
			return err
		}
	}
	return p.bringIn(ctx, env, bring)
}

// ForWriters plans the missing passwords of every writer to the ingest, the hosts included, and the ingest's list. It is empty
// for an ingest outside the project.
func ForWriters(ctx context.Context, env tool.Env, ingest project.Ingest) (Plan, error) {
	p := newPlan(env.Root())
	p.ingest = ingest
	writers, err := p.writers()
	if err != nil {
		return p, err
	}
	for _, w := range writers {
		lacks, err := lacksPassword(p.root, w)
		if err != nil {
			return p, err
		}
		if lacks {
			p.makePassword(w)
		}
	}
	return p, p.bringIn(ctx, env, writers)
}

// ForHosts plans the hosts' missing password and their line in the ingest's list. It is empty when they have one, or send
// nowhere. For an ingest outside the project, byHand says how to make the password.
func ForHosts(ctx context.Context, env tool.Env) (p Plan, byHand string, err error) {
	p = newPlan(env.Root())
	byHand, ingest, err := project.MissingHostsPassword(p.root)
	if err != nil || byHand == "" || ingest.Cluster == "" {
		return p, byHand, err
	}
	p.ingest = ingest
	p.makePassword(hostsWriter)
	return p, "", p.bringIn(ctx, env, nil)
}

// ForReceiver is ForCluster for the ingest's own cluster as if it ran LGTM, with the ingest's list from the passwords the writers have.
func ForReceiver(ctx context.Context, env tool.Env, c *model.Cluster, ingest project.Ingest, dns []DNSProvider) (Plan, error) {
	root := env.Root()
	stated, err := topology.ParseCluster(topology.ClusterFile(root, c.Name()), c.Topology())
	if err != nil {
		return Plan{root: root}, err
	}
	p := Plan{root: root, files: c.Files(), cluster: stated.Name, ingest: ingest}
	p.passwords.receives = true
	if err := p.planCluster(stated, dns); err != nil {
		return p, err
	}
	return p, p.WithIngestList(ctx, env)
}

// writers are all that send to the project's own ingest with a password: every cluster whose Alloy is derived, and the hosts.
func (p *Plan) writers() ([]writer, error) {
	if p.ingest.Cluster == "" {
		return nil, nil
	}
	entries, err := topology.EntryFiles(p.root)
	if err != nil {
		return nil, err
	}
	var out []writer
	for _, e := range entries {
		if e.Cluster == p.ingest.Cluster || !exists(topology.ClusterFile(p.root, e.Cluster)) {
			continue
		}
		c, err := topology.ReadCluster(p.root, e.Cluster)
		if err != nil {
			return nil, err
		}
		signals, err := c.Signals()
		if err != nil {
			return nil, err
		}
		byHand, err := project.ListsAlloy(p.root, e.Cluster)
		if err != nil {
			return nil, err
		}
		if len(signals) == 0 || byHand {
			continue
		}
		if e.Cluster == project.HostsUser {
			continue
		}
		out = append(out, clusterWriter(e.Cluster))
	}
	return append(out, hostsWriter), nil
}

// bringIn plans the ingest's list so that it has the passwords of the writers in bring, and those the plan makes. Without a key
// that opens them, it leaves the list and says so.
func (p *Plan) bringIn(ctx context.Context, env tool.Env, bring []writer) error {
	if p.ingest.Cluster == "" {
		return nil
	}
	p.Passwords.Ingest = p.ingest.Cluster
	for _, w := range p.passwords.missing {
		if !exists(filepath.Join(p.root, w.file)) {
			continue
		}
		if err := w.fillable(ctx, env); err != nil {
			return err
		}
	}
	if err := p.leaveHostsLine(); err != nil {
		return err
	}
	list := path.Join(LGTMFolder(p.ingest.Cluster), "ingest-htpasswd.sops.yaml")
	there := exists(filepath.Join(p.root, list))
	if !there {
		lgtm, err := project.RunsLGTM(p.root, p.ingest.Cluster)
		if err != nil {
			return err
		}
		if !lgtm && !p.passwords.receives {
			p.Passwords.NoReceiver = true
			return nil
		}
		if bring, err = p.everyone(bring); err != nil {
			return err
		}
	}
	p.Passwords.List = list
	return p.planList(ctx, env, list, there, bring)
}

// everyone is bring with every other writer, for a list that is made whole.
func (p *Plan) everyone(bring []writer) ([]writer, error) {
	if slices.Contains(bring, hostsWriter) {
		return bring, nil
	}
	all, err := p.writers()
	for _, w := range bring {
		if !slices.Contains(all, w) {
			all = append(all, w)
		}
	}
	return all, err
}

func (p *Plan) planList(ctx context.Context, env tool.Env, list string, there bool, bring []writer) error {
	var have string
	if there {
		_, values, err := openSecret(ctx, env, list)
		if errors.Is(err, secrets.ErrNoKey) {
			p.Passwords.Unopened = []string{list}
			return ctx.Err()
		} else if err != nil {
			return err
		}
		have = values[listKey]
	}
	byHand := p.passwords.hostsByHand
	made := slices.ContainsFunc(p.passwords.missing, func(w writer) bool { return !w.isHosts() || !byHand })
	known := map[string]string{}
	for _, w := range bring {
		if w.isHosts() && byHand {
			continue
		}
		lacks, err := lacksPassword(p.root, w)
		if err != nil {
			return err
		}
		if lacks {
			continue
		}
		user, password, err := w.open(ctx, env)
		switch {
		case errors.Is(err, secrets.ErrNoKey):
			p.Passwords.Unopened = append(p.Passwords.Unopened, w.file)
		case err != nil:
			return err
		case user != w.user:
			tenants, err := ReadTenants(p.root, p.ingest.Cluster, p.changed)
			if err != nil {
				return err
			}
			p.keptByHand(ByHand{w.user, user, slices.Contains(tenants.All, user)})
		default:
			known[w.user] = password
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// An empty list is no list: the gateway takes none, and `autark8s check` asks a person to fill it in.
	if !there && (len(p.Passwords.Unopened) > 0 || len(known) == 0 && !made) {
		p.Passwords.NoList = true
		return nil
	}
	action := Create
	if there {
		action = Update
		if !made && withUsers(have, known) == have {
			return nil
		}
	}
	if sealed, err := p.sharedUser(ctx, env, have, known); err != nil {
		return err
	} else if len(sealed) > 0 {
		p.Passwords.NoList, p.Passwords.Unopened = true, sealed
		return nil
	}
	p.passwords.list, p.passwords.known = list, known
	p.Changes = append(p.Changes, Change{Path: list, Action: action, secret: true})
	return nil
}

// sharedUser refuses a plan that replaces the line of a user which another cluster sends with too, by a credential made by hand. sealed
// are the credentials no key here opens, whose user can't be told.
func (p *Plan) sharedUser(ctx context.Context, env tool.Env, have string, known map[string]string) (sealed []string, err error) {
	changed := map[string]string{}
	for user, password := range known {
		if hasLine(have, user) && withUsers(have, map[string]string{user: password}) != have {
			changed[user] = clusterWriter(user).file
		}
	}
	for _, w := range p.passwords.missing {
		if hasLine(have, w.user) && (!w.isHosts() || !p.passwords.hostsByHand) {
			changed[w.user] = w.file
		}
	}
	if _, ok := changed[project.HostsUser]; ok {
		changed[project.HostsUser] = project.HostsSecrets
	}
	if len(changed) == 0 {
		return nil, nil
	}
	entries, err := topology.EntryFiles(p.root)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		w := clusterWriter(e.Cluster)
		if _, opened := known[w.user]; opened || e.Cluster == p.ingest.Cluster || !exists(filepath.Join(p.root, w.file)) {
			continue
		}
		if sends, err := sendsSomewhere(p.root, e.Cluster); err != nil {
			return nil, err
		} else if !sends {
			continue
		}
		if lacks, err := lacksPassword(p.root, w); err != nil {
			return nil, err
		} else if lacks {
			continue
		}
		user, _, err := w.open(ctx, env)
		if errors.Is(err, secrets.ErrNoKey) {
			sealed = append(sealed, w.file)
			continue
		} else if err != nil {
			return nil, err
		}
		if file, ok := changed[user]; ok && user != w.user {
			return nil, fmt.Errorf("two writers send as the user %s: %s and %s. The ingest has one password for each user, so nothing is changed: give the cluster %s the username %s and a password of its own with `sops edit %s`, or empty both to have them made", user, w.file, file, w.user, w.user, w.file)
		}
	}
	return sealed, nil
}

// sendsSomewhere says whether the cluster runs an Alloy, one derived from its signals or one it lists itself.
func sendsSomewhere(root, cluster string) (bool, error) {
	if !exists(topology.ClusterFile(root, cluster)) {
		return false, nil
	}
	c, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return false, err
	}
	if signals, err := c.Signals(); err != nil || len(signals) > 0 {
		return true, err
	}
	return project.ListsAlloy(root, cluster)
}

// keptByHand notes, once, a cluster whose credential has another user.
func (p *Plan) keptByHand(note ByHand) {
	if !slices.Contains(p.Passwords.ByHand, note) {
		p.Passwords.ByHand = append(p.Passwords.ByHand, note)
	}
}

// open is the user and the password the writer sends with.
func (w writer) open(ctx context.Context, env tool.Env) (user, password string, err error) {
	if w.isHosts() {
		value, err := secrets.Value(ctx, env, w.file, project.HostsPasswordKey)
		// Alloy reads the password from a line of its environment file, so without a newline at the end.
		return w.user, strings.TrimRight(string(value), "\r\n"), unreadable(w.file, err)
	}
	_, values, err := openSecret(ctx, env, w.file)
	return values["username"], values["password"], err
}

// fillable refuses a file without a password that no key here opens, or whose user is another than the writer's.
func (w writer) fillable(ctx context.Context, env tool.Env) error {
	if w.isHosts() {
		_, err := secrets.Open(ctx, env, w.file)
		if errors.Is(err, secrets.ErrNoKey) {
			return needsKey(w.file, err)
		}
		return unreadable(w.file, err)
	}
	switch user, _, err := w.open(ctx, env); {
	case errors.Is(err, secrets.ErrNoKey):
		return needsKey(w.file, err)
	case err != nil:
		return err
	case user != "" && user != w.user:
		return fmt.Errorf("%s has the user %s, not %s, and no password: put its password in by hand with `sops edit %s`, or empty the username to have both made", w.file, user, w.user, w.file)
	}
	return nil
}

func needsKey(file string, err error) error {
	return fmt.Errorf("%s holds no password, and is not opened to make one: run this with an admin's key: %w", file, err)
}

// leaveHostsLine keeps the plan off the hosts' line in the list while a cluster of their name sends with it.
func (p *Plan) leaveHostsLine() error {
	if p.ingest.Cluster == project.HostsUser || !exists(topology.ClusterFile(p.root, project.HostsUser)) {
		return nil
	}
	c, err := topology.ReadCluster(p.root, project.HostsUser)
	if err != nil {
		return err
	}
	if signals, err := c.Signals(); err != nil || len(signals) == 0 {
		return err
	}
	p.passwords.hostsByHand = true
	p.keptByHand(ByHand{project.HostsUser, project.HostsUser, true})
	p.Passwords.Made = slices.DeleteFunc(p.Passwords.Made, func(user string) bool { return user == project.HostsUser })
	return nil
}

func hasLine(list, user string) bool {
	return strings.HasPrefix(list, user+":") || strings.Contains(list, "\n"+user+":")
}

// withUsers is the list with one line for each user, and every other line as it is.
func withUsers(list string, users map[string]string) string {
	var out strings.Builder
	left := map[string]string{}
	for user, password := range users {
		// SHA-1 is the only hash Envoy Gateway reads.
		sum := sha1.Sum([]byte(password))
		left[user] = user + ":{SHA}" + base64.StdEncoding.EncodeToString(sum[:])
	}
	for line := range strings.Lines(list) {
		user, _, _ := strings.Cut(line, ":")
		if _, ours := users[user]; !ours {
			out.WriteString(line)
			continue
		}
		want, first := left[user]
		if !first {
			continue
		}
		delete(left, user)
		if strings.TrimRight(line, "\r\n") == want {
			out.WriteString(line)
		} else {
			out.WriteString(want + "\n")
		}
	}
	for _, user := range slices.Sorted(maps.Keys(left)) {
		if text := out.String(); text != "" && !strings.HasSuffix(text, "\n") {
			out.WriteString("\n")
		}
		out.WriteString(left[user] + "\n")
	}
	return out.String()
}

// makes says there is a password or a list to write.
func (w passwords) makes() bool { return len(w.missing) > 0 || w.list != "" }

// stage makes ready the missing passwords, and brings them and the known ones into the ingest's list. The list goes in place first:
// a run that ends before a writer's file is there leaves its password missing, so the next one makes it anew, with its line.
func (w passwords) stage(ctx context.Context, env tool.Env) (staged []secrets.Staged, err error) {
	if !w.makes() {
		return nil, nil
	}
	users := maps.Clone(w.known)
	if users == nil {
		users = map[string]string{}
	}
	for _, m := range w.missing {
		was, err := readNow(env.Root(), m.file)
		if err != nil {
			return staged, err
		}
		if lacks, err := lacksPassword(env.Root(), m); err != nil {
			return staged, err
		} else if !lacks {
			return staged, fmt.Errorf("%s got a password while this ran, and it is kept: run this again", m.file)
		}
		password, err := secrets.Password()
		if err != nil {
			return staged, err
		}
		s, err := m.give(ctx, env, was, password)
		if err != nil {
			return staged, err
		}
		staged = append(staged, s)
		if !m.isHosts() || !w.hostsByHand {
			users[m.user] = password
		}
	}
	if w.list != "" {
		s, err := stageList(ctx, env, w.list, users)
		if err != nil {
			return staged, err
		}
		staged = slices.Insert(staged, 0, s)
	}
	return staged, nil
}

// stageList makes the list ready with the users in it, from the list as it is now, which can have more lines than the plan saw.
func stageList(ctx context.Context, env tool.Env, rel string, users map[string]string) (secrets.Staged, error) {
	was, err := readNow(env.Root(), rel)
	if err != nil {
		return secrets.Staged{}, err
	}
	if was == nil {
		return stageSecret(ctx, env, rel, "lgtm", "ingest-htpasswd", "Opaque", map[string]string{listKey: withUsers("", users)})
	}
	list, values, err := openSecret(ctx, env, rel)
	if err != nil {
		return secrets.Staged{}, err
	}
	return secrets.Stage(ctx, env, rel, was, list.field(listKey, withUsers(values[listKey], users)))
}

// readNow is the file's bytes, or nil when there is none.
func readNow(root, rel string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

// lock keeps every other command that makes passwords in the project waiting until unlock.
func lock(ctx context.Context, root string) (unlock func(), err error) {
	folder, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { folder.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			folder.Close()
			return nil, fmt.Errorf("lock %s: %w", root, err)
		}
		select {
		case <-ctx.Done():
			folder.Close()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// give makes the writer's file ready with the password. was is the file as read before it was seen to have none, or nil.
func (w writer) give(ctx context.Context, env tool.Env, was []byte, password string) (secrets.Staged, error) {
	there := was != nil
	hosts := secrets.Field{Key: []string{project.HostsPasswordKey}, Value: password}
	switch {
	case w.isHosts() && there:
		return secrets.Stage(ctx, env, w.file, was, hosts)
	case w.isHosts():
		return secrets.StageNew(ctx, env, w.file, map[string]string{project.HostsPasswordKey: password}, hosts)
	case !there:
		return stageSecret(ctx, env, w.file, alloyNamespace, "alloy-ingest", "Opaque", map[string]string{"username": w.user, "password": password})
	}
	s, _, err := openSecret(ctx, env, w.file)
	if err != nil {
		return secrets.Staged{}, err
	}
	username := s.field("username", w.user)
	username.Public = true
	return secrets.Stage(ctx, env, w.file, was, username, s.field("password", password))
}

// credentials are the files that hold a password for the ingest: every cluster's but the ingest's own, and the hosts'.
func credentials(root string, ingest project.Ingest) ([]string, error) {
	entries, err := topology.EntryFiles(root)
	if err != nil {
		return nil, err
	}
	var writers []writer
	for _, e := range entries {
		if e.Cluster != ingest.Cluster {
			writers = append(writers, clusterWriter(e.Cluster))
		}
	}
	var files []string
	for _, w := range append(writers, hostsWriter) {
		lacks, err := lacksPassword(root, w)
		if err != nil {
			return nil, err
		}
		if !lacks {
			files = append(files, w.file)
		}
	}
	return files, nil
}

// stageSecret makes a new Kubernetes Secret ready, which states its type unless that is empty. Every value but a username is a secret.
func stageSecret(ctx context.Context, env tool.Env, rel, namespace, name, typ string, values map[string]string) (secrets.Staged, error) {
	var fields []secrets.Field
	for key, value := range values {
		fields = append(fields, secrets.Field{Key: []string{"stringData", key}, Value: value, Public: key == "username"})
	}
	return secrets.StageNew(ctx, env, rel, struct {
		APIVersion string            `yaml:"apiVersion"`
		Kind       string            `yaml:"kind"`
		Metadata   map[string]string `yaml:"metadata"`
		Type       string            `yaml:"type,omitempty"`
		StringData map[string]string `yaml:"stringData"`
	}{"v1", "Secret", map[string]string{"name": name, "namespace": namespace}, typ, values}, fields...)
}
