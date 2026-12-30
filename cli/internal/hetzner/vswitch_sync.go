// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

type switchInputs map[string][]byte

func (files switchInputs) load(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		files[path] = data
	}
	return data, err
}

func decodeOne(path string, data []byte, target any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(target); err != nil || dec.Decode(new(yaml.Node)) != io.EOF {
		return fmt.Errorf("%s: invalid topology YAML", path)
	}
	return nil
}

func (files switchInputs) check() error {
	for path, raw := range files {
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, current) {
			return fmt.Errorf("%s changed, preview again", path)
		}
	}
	return nil
}

func (files switchInputs) desired(root string, clusters []string, servers []server) (map[int]string, error) {
	hosts := map[string]bool{}
	for _, c := range clusters {
		var cluster struct {
			Hosts []yaml.Node
		}
		path := topology.ClusterFile(root, c)
		raw, err := files.load(path)
		if err != nil {
			return nil, err
		}
		if err := topology.CheckFile(topology.ClusterKind, c, raw); err != nil {
			return nil, err
		}
		if err := decodeOne(path, raw, &cluster); err != nil {
			return nil, err
		}
		if len(cluster.Hosts) == 0 {
			return nil, fmt.Errorf("cluster %s: empty hosts", c)
		}
		seen := map[string]bool{}
		for _, h := range cluster.Hosts {
			if h.Tag != "!!str" || topology.CheckName(topology.HostKind, h.Value) != nil || seen[h.Value] {
				return nil, fmt.Errorf("cluster %s: invalid or duplicate host %q", c, h.Value)
			}
			seen[h.Value] = true
			hosts[h.Value] = true
		}
	}
	wanted := claims{}
	for _, name := range slices.Sorted(maps.Keys(hosts)) {
		raw, err := files.load(topology.HostFile(root, name))
		if err != nil {
			return nil, err
		}
		h, err := resolve(name, raw)
		if err != nil {
			return nil, err
		}
		if h.Number == 0 {
			return nil, fmt.Errorf("%s requires a provider_id", name)
		}
		s, err := h.match(servers)
		if err != nil {
			return nil, err
		}
		if s.Number == 0 || s.Cancelled == nil || *s.Cancelled {
			return nil, fmt.Errorf("%s: no active Robot server %d at %s", name, h.Number, h.Address)
		}
		if err := wanted.add(name, s.Number); err != nil {
			return nil, err
		}
	}
	return wanted, nil
}

type membership struct {
	add, remove []int
	pending     bool
}

func differences(out io.Writer, n network, servers []server, wanted map[int]string) (membership, error) {
	var diff membership
	inventory := map[int]string{}
	ips := map[string]int{}
	for _, s := range servers {
		if _, seen := inventory[s.Number]; seen || s.IP != "" && ips[s.IP] != 0 {
			return diff, fmt.Errorf("ambiguous Robot server %d or address %s", s.Number, s.IP)
		}
		inventory[s.Number] = s.IP
		ips[s.IP] = s.Number
	}
	for _, m := range n.Server {
		if inventory[m.Number] != m.IP {
			return diff, fmt.Errorf("server %d address %s disagrees with Robot inventory", m.Number, m.IP)
		}
		switch m.Status {
		case "in process":
			fmt.Fprintf(out, "Pending server %d %s (in process)\n", m.Number, m.IP)
			diff.pending = true
		case "failed":
			return diff, fmt.Errorf("server %d failed, check Robot status before syncing", m.Number)
		case "ready":
			if wanted[m.Number] == "" {
				diff.remove = append(diff.remove, m.Number)
			} else {
				fmt.Fprintf(out, "Keep server %d %s\n", m.Number, m.IP)
			}
		}
		delete(wanted, m.Number)
	}
	diff.add = slices.Sorted(maps.Keys(wanted))
	slices.Sort(diff.remove)
	return diff, nil
}

func reportBatch(out io.Writer, action, result string, ids []int) {
	for _, id := range ids {
		if result == "" {
			fmt.Fprintf(out, "%s server %d\n", action, id)
		} else {
			fmt.Fprintf(out, "%s server %d %s\n", action, id, result)
		}
	}
}

func outcome(err error) string {
	if err == nil {
		return "queued"
	}
	var rejected rejection
	if errors.As(err, &rejected) {
		return "refused"
	}
	return "uncertain"
}

func (r robot) changeMembers(ctx context.Context, id int, method string, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	form := url.Values{}
	for _, number := range ids {
		form.Add("server[]", strconv.Itoa(number))
	}
	return r.request(ctx, method, switchPath(id)+"/server", strings.NewReader(form.Encode()), nil)
}

func (r robot) submit(ctx context.Context, out io.Writer, id int, diff membership) error {
	err := r.changeMembers(ctx, id, http.MethodPost, diff.add)
	reportBatch(out, "Add", outcome(err), diff.add)
	if err != nil {
		reportBatch(out, "Remove", "unattempted", diff.remove)
		return err
	}
	err = r.changeMembers(ctx, id, http.MethodDelete, diff.remove)
	reportBatch(out, "Remove", outcome(err), diff.remove)
	return err
}

func (r robot) create(ctx context.Context, name string, vlan int, rows []summary) (int, error) {
	form := url.Values{"name": {name}, "vlan": {strconv.Itoa(vlan)}}
	var n network
	if err := r.request(ctx, http.MethodPost, "/vswitch", strings.NewReader(form.Encode()), &n); err != nil {
		return 0, fmt.Errorf("creation %s: %w", outcome(err), err)
	}
	if err := n.validate(); err != nil {
		return 0, err
	}
	if n.Name != name || n.VLAN != vlan || *n.Cancelled || len(n.Server) != 0 || len(n.Subnet) != 0 {
		return 0, fmt.Errorf("unexpected created vSwitch details for ID %d", n.ID)
	}
	for _, s := range rows {
		if s.ID == n.ID {
			return 0, fmt.Errorf("Robot reused ID %d", n.ID)
		}
	}
	return n.ID, nil
}

// declaration is what a sync reads from the vSwitch's file.
type declaration struct {
	id, vlan int
	clusters []string
}

func declared(v *model.VSwitch) (d declaration, err error) {
	if d.id, err = v.ID(); err != nil {
		return d, err
	}
	if d.vlan, err = v.VLAN(); err != nil {
		return d, err
	}
	if _, err = v.Subnets(); err != nil {
		return d, err
	}
	d.clusters, err = v.Clusters()
	return d, err
}

// CheckSyncable refuses a vSwitch whose file alone rules out a sync.
func CheckSyncable(name string, v *model.VSwitch) error {
	d, err := declared(v)
	if err == nil && d.id == 0 && d.vlan == 0 {
		err = fmt.Errorf("%s needs a vlan before creation", name)
	}
	return err
}

// CheckDeletable refuses a vSwitch that the project's files rule out deleting.
func CheckDeletable(name string, v *model.VSwitch) error {
	id, err := v.ID()
	if err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("%s lacks a provider_id binding", name)
	}
	clusters, err := v.Clusters()
	if err != nil {
		return err
	}
	if len(clusters) != 0 {
		return fmt.Errorf("%s still has cluster references", name)
	}
	return v.CheckConflicts(id, 0)
}

// reportNetwork prints what the refresh of the vSwitch's file changes.
func reportNetwork(out io.Writer, path string, change model.NetworkChange) {
	for _, m := range change.Moved {
		fmt.Fprintf(out, "Warning: %s routing table %d -> %d, reapply affected node configuration\n", m.Subnet, m.From, m.To)
	}
	if !change.Changed() {
		return
	}
	fmt.Fprintf(out, "Update %s VLAN %d -> %d\n", path, change.VLANWas, change.VLAN)
	if change.SubnetsReplaced {
		for _, s := range change.SubnetsWere {
			fmt.Fprintf(out, "old subnet %s gateway %s\n", s.CIDR(), s.Gateway)
		}
		for _, s := range change.Subnets {
			fmt.Fprintf(out, "new subnet %s gateway %s\n", s.CIDR(), s.Gateway)
		}
	}
}

// warn prints the line about what is wrong and not used, when there is one.
func warn(out io.Writer, p *model.Project) {
	if warning := p.Elsewhere(); warning != "" {
		fmt.Fprintln(out, warning)
	}
}

func SyncSwitch(ctx context.Context, root, name string, out, warnings io.Writer, apply bool) error {
	p := model.Open(root)
	v, err := p.VSwitch(name)
	if err != nil {
		return err
	}
	defer v.Close()
	if err := CheckSyncable(name, v); err != nil {
		return err
	}
	d, err := declared(v)
	if err != nil {
		return err
	}
	v.WarnUnused()
	r, err := accountRobot(ctx, root)
	if err != nil {
		return err
	}
	rows, err := r.switches(ctx, false)
	if err != nil {
		return err
	}
	n := network{}
	create := d.id == 0
	if create {
		for _, s := range rows {
			if !*s.Cancelled && (s.Name == name || s.VLAN == d.vlan) {
				return fmt.Errorf("%s: Robot ID %d already exists with this name or VLAN, verify status and repair the binding or import explicitly", name, s.ID)
			}
		}
		n.Name, n.VLAN = name, d.vlan
	} else {
		n, err = r.resolve(ctx, rows, name, d.id)
		if err != nil {
			return err
		}
	}
	if err := v.CheckConflicts(n.ID, n.VLAN); err != nil {
		return err
	}
	var servers []server
	if len(d.clusters) > 0 || len(n.Server) > 0 {
		servers, err = r.servers(ctx)
		if err != nil {
			return err
		}
	}
	files := switchInputs{}
	wanted, err := files.desired(root, d.clusters, servers)
	if err != nil {
		return err
	}
	if create {
		fmt.Fprintf(out, "Create %s VLAN %d and save confirmed provider_id in %s\n", name, n.VLAN, v.Path())
	} else {
		n.summary.print(out)
	}
	diff, err := differences(out, n, servers, wanted)
	if err != nil {
		return err
	}
	refresh, err := v.SetNetwork(n.VLAN, n.Subnet)
	if err != nil {
		return err
	}
	warn(warnings, p)
	reportNetwork(out, v.Path(), refresh)
	changed := refresh.Changed()
	if len(d.clusters) == 0 && len(n.Server) > 0 {
		fmt.Fprintln(out, "Warning: explicit empty clusters will disconnect all servers")
	}
	reportBatch(out, "Add", "", diff.add)
	reportBatch(out, "Remove", "", diff.remove)
	changes := create || changed || len(diff.add)+len(diff.remove) > 0
	check := "autark8s hetzner vswitch status " + name
	if diff.pending {
		fmt.Fprintln(out, "Check readiness with", check)
		if changes {
			return errors.New("pending work, changes outstanding, rerun when ready")
		}
		return nil
	}
	if !changes {
		fmt.Fprintln(out, "No changes")
		return nil
	}
	if !apply {
		return nil
	}
	if err := files.check(); err != nil {
		return err
	}
	ready := v.Check
	if create {
		ready = v.CheckBinding
	}
	if err := ready(); err != nil {
		return err
	}
	if create {
		n.ID, err = r.create(ctx, name, n.VLAN, rows)
		if err != nil {
			return fmt.Errorf("%w, verify Robot with list and status before retrying %s", err, v.Path())
		}
		if err := v.CheckConflicts(n.ID, n.VLAN); err != nil {
			return fmt.Errorf("%w, verify created ID %d manually", err, n.ID)
		}
		fmt.Fprintf(out, "Created %s ID %d\n", name, n.ID)
	}
	if create || changed {
		err := v.SetID(n.ID)
		if err == nil {
			err = v.Save()
		}
		if err != nil {
			return fmt.Errorf("Robot ID %d, cannot save %s, verify binding manually before retry: %w", n.ID, v.Path(), err)
		}
	}
	if len(diff.add)+len(diff.remove) == 0 {
		return nil
	}
	if err := errors.Join(v.Check(), files.check()); err != nil {
		return err
	}
	err = r.submit(ctx, out, n.ID, diff)
	fmt.Fprintln(out, "Check readiness with", check)
	if err != nil {
		return fmt.Errorf("%w, verify in Robot and rerun after ready", err)
	}
	return nil
}

// confirmed says whether Robot shows the vSwitch as cancelled or gone; it fails when Robot can't be asked.
func (r robot) confirmed(ctx context.Context, id int, name string) (bool, error) {
	n, err := r.detail(ctx, id)
	if err == missingSwitch {
		rows, err := r.switches(ctx, true)
		return err == nil && !slices.ContainsFunc(rows, func(s summary) bool { return s.ID == id }), err
	}
	return err == nil && n.Name == name && *n.Cancelled, err
}

// alreadyCancelled accepts the documented 409 and the 404 that Robot sends.
func alreadyCancelled(err error) bool {
	var refused rejection
	return errors.As(err, &refused) && (refused.is(http.StatusConflict, "CONFLICT") || refused.is(http.StatusNotFound, "NOT_FOUND"))
}

func DeleteSwitch(ctx context.Context, root, name string, out, warnings io.Writer, apply bool) error {
	p := model.Open(root)
	v, err := p.VSwitch(name)
	if err != nil {
		return err
	}
	defer v.Close()
	if err := CheckDeletable(name, v); err != nil {
		return err
	}
	id, err := v.ID()
	if err != nil {
		return err
	}
	v.WarnUnused()
	r, err := accountRobot(ctx, root)
	if err != nil {
		return err
	}
	rows, err := r.switches(ctx, false)
	if err != nil {
		return err
	}
	n, err := r.resolve(ctx, rows, name, id)
	if err != nil {
		return err
	}
	warn(warnings, p)
	n.print(out)
	for _, m := range n.Server {
		if m.Status != "ready" {
			fmt.Fprintf(out, "Warning: server %d reports %s. Immediate cancellation includes this server.\n", m.Number, m.Status)
		}
	}
	fmt.Fprintf(out, "Cancel %s ID %d immediately and delete %s after confirmation\n", name, id, v.Path())
	if !apply {
		return nil
	}
	if err := v.Check(); err != nil {
		return err
	}
	err = r.request(ctx, http.MethodDelete, switchPath(id), strings.NewReader("cancellation_date=now"), nil)
	var cancelled bool
	var unread error
	if err == nil || alreadyCancelled(err) {
		cancelled, unread = r.confirmed(ctx, id, name)
	}
	if unread != nil {
		return fmt.Errorf("cancellation unconfirmed for ID %d, kept %s, verify in Robot: %w", id, v.Path(), unread)
	}
	if err != nil && !cancelled {
		return fmt.Errorf("cancellation %s for ID %d, verify in Robot before retry: %w", outcome(err), id, err)
	}
	if !cancelled {
		return fmt.Errorf("cancellation unconfirmed for ID %d, kept %s, verify in Robot", id, v.Path())
	}
	if err := v.Delete(); err != nil {
		return fmt.Errorf("cancelled ID %d, review %s manually: %w", id, v.Path(), err)
	}
	fmt.Fprintf(out, "Cancelled ID %d and removed %s\n", id, v.Path())
	return nil
}
