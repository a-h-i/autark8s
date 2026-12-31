// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

var missingSwitch = errors.New("Robot vSwitch not found")

var incomplete = errors.New("incomplete Robot vSwitch identity, server or subnet list")

type summary struct {
	ID, VLAN  int
	Name      string
	Cancelled *bool
}

type member struct {
	Number int    `json:"server_number"`
	IP     string `json:"server_ip"`
	Status string
}

type network struct {
	summary
	Server []member
	Subnet []topology.Subnet
}

func (s summary) valid() bool {
	return s.ID > 0 && topology.ValidVLAN(s.VLAN) && strings.TrimSpace(s.Name) != "" && strings.IndexFunc(s.Name, unicode.IsControl) < 0 && s.Cancelled != nil
}

func (s summary) print(out io.Writer) {
	state := "active"
	if *s.Cancelled {
		state = "cancelled"
	}
	fmt.Fprintf(out, "%s ID %d VLAN %d %s\n", printable.Text(s.Name), s.ID, s.VLAN, state)
}

func (n network) print(out io.Writer) {
	n.summary.print(out)
	for _, s := range n.Subnet {
		fmt.Fprintf(out, "subnet %s gateway %s\n", printable.Text(s.CIDR()), printable.Text(s.Gateway))
	}
	for _, m := range n.Server {
		fmt.Fprintf(out, "server %d %s %s\n", m.Number, m.IP, m.Status)
	}
}

func (n network) validate() error {
	if !n.valid() || n.Server == nil || n.Subnet == nil {
		return incomplete
	}
	numbers := map[int]bool{}
	ips := map[string]bool{}
	for _, m := range n.Server {
		if m.Number < 1 || topology.CheckIPv4(m.IP) != nil || numbers[m.Number] || ips[m.IP] {
			return errors.New("invalid or duplicate Robot member")
		}
		numbers[m.Number] = true
		ips[m.IP] = true
		switch m.Status {
		case "ready", "in process", "failed":
		default:
			return fmt.Errorf("unknown status for server %d", m.Number)
		}
	}
	for _, s := range n.Subnet {
		if s.IP == "" || s.Mask == nil || s.Gateway == "" {
			return incomplete
		}
	}
	return nil
}

func (r robot) switches(ctx context.Context, confirm bool) ([]summary, error) {
	var rows []summary
	err := r.get(ctx, "/vswitch", &rows)
	if !confirm && isAbsent(err, "NOT_FOUND") {
		return []summary{}, nil
	}
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, errors.New("missing Robot vSwitch list")
	}
	seen := map[int]bool{}
	for _, s := range rows {
		if !s.valid() || seen[s.ID] {
			return nil, errors.New("invalid or duplicate Robot vSwitch identity")
		}
		seen[s.ID] = true
	}
	return rows, nil
}

func switchPath(id int) string { return fmt.Sprintf("/vswitch/%d", id) }

func (r robot) detail(ctx context.Context, id int) (network, error) {
	var n network
	err := r.get(ctx, switchPath(id), &n)
	if isAbsent(err, "NOT_FOUND") {
		return n, missingSwitch
	}
	if err != nil {
		return n, err
	}
	if err := n.validate(); err != nil {
		return n, err
	}
	if n.ID != id {
		return n, fmt.Errorf("vSwitch ID %d mismatch", id)
	}
	return n, nil
}

func (r robot) resolve(ctx context.Context, rows []summary, name string, id int) (network, error) {
	var match summary
	for _, s := range rows {
		if id != 0 {
			if s.ID != id {
				continue
			}
			if s.Name != name {
				return network{}, fmt.Errorf("%s: provider_id %d renamed to %s, verify binding", name, id, printable.Text(s.Name))
			}
			if *s.Cancelled {
				return network{}, fmt.Errorf("%s: provider_id %d cancelled, verify binding", name, id)
			}
		}
		if s.Name != name || *s.Cancelled {
			continue
		}
		if match.ID != 0 {
			return network{}, fmt.Errorf("multiple active Robot vSwitches named %s", name)
		}
		match = s
	}
	if match.ID == 0 {
		if id != 0 {
			return network{}, fmt.Errorf("%s: stale provider_id %d missing from Robot, verify with hetzner vswitch list", name, id)
		}
		return network{}, fmt.Errorf("no active Robot vSwitch named %s", name)
	}
	n, err := r.detail(ctx, match.ID)
	if err != nil {
		return network{}, fmt.Errorf("%s ID %d: %w", name, match.ID, err)
	}
	if n.Name != name || n.VLAN != match.VLAN || *n.Cancelled {
		return network{}, fmt.Errorf("Robot detail mismatch or cancellation for %s ID %d", name, match.ID)
	}
	return n, nil
}

func ListSwitches(ctx context.Context, root string, out io.Writer) error {
	r, err := accountRobot(ctx, root)
	if err != nil {
		return err
	}
	rows, err := r.switches(ctx, false)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		fmt.Fprintln(out, "No Robot vSwitches")
	}
	for _, s := range rows {
		s.print(out)
	}
	return nil
}

func SwitchStatus(ctx context.Context, root, name string, out, warnings io.Writer) error {
	p := model.Open(root)
	v, err := p.VSwitch(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	id := 0
	if err == nil {
		defer v.Close()
		if id, err = v.ID(); err != nil {
			return err
		}
		v.WarnUnused("clusters")
	}
	r, err := accountRobot(ctx, root)
	if err != nil {
		return err
	}
	rows, err := r.switches(ctx, false)
	if err != nil {
		return err
	}
	warn(warnings, p)
	if id != 0 {
		for _, s := range rows {
			if s.ID == id && *s.Cancelled {
				s.print(out)
				return fmt.Errorf("cancelled binding %s ID %d", name, id)
			}
		}
	}
	n, err := r.resolve(ctx, rows, name, id)
	if err != nil {
		return err
	}
	n.print(out)
	for _, m := range n.Server {
		if m.Status == "failed" {
			return fmt.Errorf("server %d failed, check Robot before syncing", m.Number)
		}
	}
	return nil
}

// ImportSwitch plans the file of a vSwitch that Robot has, in the project p at root.
func ImportSwitch(ctx context.Context, p *model.Project, root string, v project.VSwitch) (*model.NewVSwitch, error) {
	if err := topology.CheckName(topology.VSwitchKind, v.Name); err != nil {
		return nil, err
	}
	for _, c := range v.Clusters {
		if err := topology.CheckName(topology.ClusterKind, c); err != nil {
			return nil, err
		}
	}
	r, err := accountRobot(ctx, root)
	if err != nil {
		return nil, err
	}
	rows, err := r.switches(ctx, false)
	if err != nil {
		return nil, err
	}
	n, err := r.resolve(ctx, rows, v.Name, 0)
	if err != nil {
		return nil, err
	}
	v.ID, v.VLAN, v.Subnets = n.ID, n.VLAN, n.Subnet
	return p.AddVSwitch(v)
}
