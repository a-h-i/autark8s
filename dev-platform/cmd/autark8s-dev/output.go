// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/rootca"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func printJSON(w io.Writer, answer any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(answer)
}

// showNamespaces writes the answer as JSON, or the namespaces as a table.
func showNamespaces(w io.Writer, asJSON bool, answer any, namespaces []protocol.Namespace) error {
	if asJSON {
		return printJSON(w, answer)
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAME\tGATEWAYS\tSUFFIX\tSTATUS")
	for _, ns := range namespaces {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", ns.Name, joinGateways(ns.Gateways), ns.Suffix, namespaceStatus(ns))
	}
	return table.Flush()
}

// namespaceStatus is "up" or "down" for the namespace's network, or "creating" for a namespace not yet created.
func namespaceStatus(ns protocol.Namespace) string {
	switch {
	case ns.State == protocol.NamespaceCreating:
		return "creating"
	case ns.NetworkExists:
		return "up"
	default:
		return "down"
	}
}

// showServers writes the answer as JSON, or the servers as a table.
func showServers(w io.Writer, asJSON bool, answer any, servers []protocol.Server) error {
	if asJSON {
		return printJSON(w, answer)
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "ID\tNAME\tNAMESPACE\tADDRESS\tHARDWARE\tSTATUS")
	for _, s := range servers {
		name := s.Name
		if name == "" {
			name = "-"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, name, s.Namespace, s.Address, hardware(s), serverStatus(s))
	}
	return table.Flush()
}

// hardware is a server's CPU, memory and drives in short, such as "Intel Core i7-6700, 16 GiB, nvme 512G + hdd 4000G".
func hardware(s protocol.Server) string {
	cpu := s.CPU
	if cpu == "" {
		cpu = fmt.Sprintf("%d CPUs", s.Cores*s.ThreadsPerCore)
	}
	drives := make([]string, len(s.Drives))
	for i, d := range s.Drives {
		drives[i] = fmt.Sprintf("%s %dG", d.Type, d.CapacityGiB)
	}
	return fmt.Sprintf("%s, %s, %s", cpu, memory(s.MemoryMiB), strings.Join(drives, " + "))
}

// memory is a size in GiB when it is a whole number of them, and in MiB otherwise.
func memory(mib int) string {
	if mib%1024 == 0 {
		return fmt.Sprintf("%d GiB", mib/1024)
	}
	return fmt.Sprintf("%d MiB", mib)
}

// cpu is a server's CPU in full, such as "Intel Core i7-6700, 4 cores, 8 threads".
func cpu(s protocol.Server) string {
	layout := fmt.Sprintf("%d cores, %d threads", s.Cores, s.Cores*s.ThreadsPerCore)
	if s.CPU == "" {
		return "the workstation's, " + layout
	}
	return s.CPU + ", " + layout
}

// serverStatus is the VM's state, or "creating" or "removing" for a server whose creation or removal has not ended.
func serverStatus(s protocol.Server) string {
	if s.State == protocol.ServerCreating || s.State == protocol.ServerRemoving {
		return string(s.State)
	}
	return string(s.VM)
}

// sshCommand is how to log in to a server.
func sshCommand(s protocol.Server) string {
	return "ssh root@" + s.Address.String()
}

// showServer writes one server in full, as JSON or as a field on each line.
func showServer(w io.Writer, asJSON bool, s protocol.Server) error {
	if asJSON {
		return printJSON(w, s)
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	row := func(field, format string, args ...any) {
		fmt.Fprintf(table, "%s:\t"+format+"\n", append([]any{field}, args...)...)
	}
	row("ID", "%s", s.ID)
	if s.Name != "" {
		row("Name", "%s", s.Name)
	}
	row("Namespace", "%s", s.Namespace)
	row("Status", "%s", serverStatus(s))
	row("Address", "%s/%d via %s", s.Address, s.Gateway.Bits(), s.Gateway.Addr())
	row("Resolver", "%s", s.Resolver)
	row("MAC", "%s", s.MAC)
	row("CPU", "%s", cpu(s))
	row("Memory", "%s", memory(s.MemoryMiB))
	for i, d := range s.Drives {
		model := ""
		if d.Model != "" {
			model = ", model " + d.Model
		}
		row(fmt.Sprintf("Drive %d", i), "%s, %d GiB%s, serial %s", d.Type, d.CapacityGiB, model, d.Serial)
	}
	row("Image", "%s", s.Image)
	for _, key := range s.SSHKeys {
		row("SSH key", "%s", shortKey(key))
	}
	row("Unit", "%s", s.Unit)
	row("Uplink", "%s", s.Uplink)
	row("vSwitches", "%s", orNone(strings.Join(s.VSwitches, ", ")))
	row("Files", "%s", s.Files)
	row("Console", "%s", filepath.Join(s.Files, protocol.ConsoleFile))
	return table.Flush()
}

// showServices writes the answer as JSON, or the services as a table.
func showServices(w io.Writer, asJSON bool, answer any, services []protocol.Service) error {
	if asJSON {
		return printJSON(w, answer)
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAMESPACE\tSERVICE\tSTATUS\tADDRESS\tZONES")
	for _, s := range services {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", s.Namespace, s.Kind, serviceStatus(s), s.Address, orNone(strings.Join(s.Zones, ",")))
	}
	return table.Flush()
}

func certificateEnded(s protocol.Service) bool {
	return s.CertificateEnds != nil && time.Now().After(*s.CertificateEnds)
}

func serviceStatus(s protocol.Service) string {
	if certificateEnded(s) {
		return string(s.State) + ", its certificate ended"
	}
	return string(s.State)
}

// showService writes a service as JSON, or in full for a person, its key's secret included.
func showService(w io.Writer, asJSON bool, s protocol.Service) error {
	if asJSON {
		return printJSON(w, s)
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	row := func(field, format string, args ...any) {
		fmt.Fprintf(table, "%s:\t"+format+"\n", append([]any{field}, args...)...)
	}
	row("Namespace", "%s", s.Namespace)
	row("Service", "%s", s.Kind)
	row("Status", "%s", serviceStatus(s))
	row("Address", "%s", s.Address)
	if s.Kind == protocol.ServiceDNS {
		row("Zones", "%s", orNone(strings.Join(s.Zones, ", ")))
	}
	if s.Directory != "" {
		row("Directory", "%s", s.Directory)
	}
	if s.KnownHosts != "" {
		row("Known hosts", "%s", s.KnownHosts)
	}
	if s.Key != nil {
		row("Key name", "%s", s.Key.Name)
		row("Algorithm", "%s", s.Key.Algorithm)
		if s.Key.Secret != "" {
			row("Secret", "%s", s.Key.Secret)
		}
	}
	if s.Endpoint != "" {
		row("Endpoint", "%s", s.Endpoint)
	}
	if s.AccessKey != nil {
		row("Access key", "%s", s.AccessKey.ID)
		if s.AccessKey.Secret != "" {
			row("Secret key", "%s", s.AccessKey.Secret)
		}
	}
	if s.Credential != nil {
		row("User", "%s", s.Credential.User)
		if s.Credential.Password != "" {
			row("Password", "%s", s.Credential.Password)
		}
	}
	if s.Issuer != "" {
		row("Issuer", "%s", s.Issuer)
	}
	if s.CertificateEnds != nil {
		row("Certificate until", "%s", s.CertificateEnds.Format(time.DateTime+" MST"))
	}
	row("Image", "%s", s.Image)
	row("Unit", "%s", s.Unit)
	row("Files", "%s", s.Files)
	if err := table.Flush(); err != nil {
		return err
	}
	for _, kind := range s.Made {
		fmt.Fprintf(w, "\nThe namespace had no %s service: this start made it too.\n", kind)
	}
	if s.Root == "" {
		return nil
	}
	chained := "every certificate it issues chains"
	if s.Kind == protocol.ServiceOIDC {
		chained = "its certificate chains"
	}
	_, err := fmt.Fprintf(w, "\nThe root %s to:\n\n%s", chained, s.Root)
	return err
}

// showRecords prints one row per address, including each address of a shared name.
func showRecords(w io.Writer, asJSON bool, records []protocol.Record) error {
	if asJSON {
		return printJSON(w, protocol.RecordList{Records: records})
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAME\tADDRESS")
	for _, record := range records {
		fmt.Fprintf(table, "%s\t%s\n", record.Name, record.Address)
	}
	return table.Flush()
}

// showZones writes the zones as JSON, or one to a line.
func showZones(w io.Writer, asJSON bool, zones []string) error {
	if zones == nil {
		zones = []string{}
	}
	if asJSON {
		return printJSON(w, protocol.ZoneList{Zones: zones})
	}
	for _, zone := range zones {
		if _, err := fmt.Fprintln(w, zone); err != nil {
			return err
		}
	}
	return nil
}

// showBuckets writes the answer as JSON, or the buckets as a table.
func showBuckets(w io.Writer, asJSON bool, buckets []protocol.Bucket) error {
	if asJSON {
		return printJSON(w, protocol.BucketList{Buckets: buckets})
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAME\tVERSIONING\tOBJECT LOCK")
	for _, b := range buckets {
		lock := "no"
		if b.ObjectLock {
			lock = "yes"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\n", b.Name, b.Versioning, lock)
	}
	return table.Flush()
}

// showUsers writes the users as JSON, or as a table of their names, roles and emails.
func showUsers(w io.Writer, asJSON bool, users []protocol.User) error {
	if users == nil {
		users = []protocol.User{}
	}
	if asJSON {
		return printJSON(w, protocol.UserList{Users: users})
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAME\tROLES\tEMAIL")
	for _, u := range users {
		fmt.Fprintf(table, "%s\t%s\t%s\n", u.Name, orNone(strings.Join(u.Roles, ",")), orNone(u.Email))
	}
	return table.Flush()
}

// showRepositories writes the repositories as JSON, or as a table of their names and URLs.
func showRepositories(w io.Writer, asJSON bool, repositories []protocol.Repository) error {
	if repositories == nil {
		repositories = []protocol.Repository{}
	}
	if asJSON {
		return printJSON(w, protocol.RepositoryList{Repositories: repositories})
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAME\tURL")
	for _, r := range repositories {
		fmt.Fprintf(table, "%s\t%s\n", r.Name, r.URL)
	}
	return table.Flush()
}

// showGitKeys writes the keys as JSON, or as a table of their names, access and fingerprints.
func showGitKeys(w io.Writer, asJSON bool, keys []protocol.GitKey) error {
	if keys == nil {
		keys = []protocol.GitKey{}
	}
	if asJSON {
		return printJSON(w, protocol.GitKeyList{Keys: keys})
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAME\tACCESS\tFINGERPRINT")
	for _, k := range keys {
		fmt.Fprintf(table, "%s\t%s\t%s\n", k.Name, k.Access, k.Fingerprint)
	}
	return table.Flush()
}

// showVSwitches writes the answer as JSON, or the vSwitches as a table.
func showVSwitches(w io.Writer, asJSON bool, answer any, switches []protocol.ProviderVSwitch) error {
	if asJSON {
		return printJSON(w, answer)
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "ID\tNAME\tNAMESPACE\tVLAN\tGATEWAYS\tSERVERS\tSTATUS")
	for _, v := range switches {
		fmt.Fprintf(table, "%s\t%s\t%s\t%d\t%s\t%s\t%s\n", v.ID, orNone(v.Name), v.Namespace, v.VLAN, joinGateways(v.Gateways),
			orNone(strings.Join(v.Servers, ",")), v.State)
	}
	return table.Flush()
}

// showVSwitch writes one vSwitch in full, as JSON or as a field on each line, with the name and address of each
// server attached to it.
func showVSwitch(w io.Writer, asJSON bool, v protocol.ProviderVSwitch, servers []protocol.Server) error {
	if asJSON {
		return printJSON(w, v)
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	row := func(field, format string, args ...any) {
		fmt.Fprintf(table, "%s:\t"+format+"\n", append([]any{field}, args...)...)
	}
	row("ID", "%s", v.ID)
	if v.Name != "" {
		row("Name", "%s", v.Name)
	}
	row("Namespace", "%s", v.Namespace)
	row("Status", "%s", v.State)
	row("VLAN", "%d", v.VLAN)
	for _, gateway := range v.Gateways {
		row("Gateway", "%s", gateway)
	}
	if v.Interface == "" {
		row("Interface", "missing: run autark8s-dev namespace up %s to make it again", v.Namespace)
	} else {
		row("Interface", "%s", v.Interface)
	}
	if len(v.Servers) == 0 {
		row("Servers", "none")
	}
	for _, id := range v.Servers {
		i := slices.IndexFunc(servers, func(s protocol.Server) bool { return s.ID == id })
		if i < 0 {
			row("Server", "%s", id)
			continue
		}
		row("Server", "%s, %s, %s", id, orNone(servers[i].Name), servers[i].Address)
	}
	return table.Flush()
}

func joinGateways(gateways []netip.Prefix) string {
	texts := make([]string, len(gateways))
	for i, gateway := range gateways {
		texts[i] = gateway.String()
	}
	return strings.Join(texts, ",")
}

// orNone is a text, or "-" for an empty one.
func orNone(text string) string {
	if text == "" {
		return "-"
	}
	return text
}

// shortKey is a public key's type and comment, without its long middle.
func shortKey(key string) string {
	fields := strings.Fields(key)
	if len(fields) < 2 {
		return key
	}
	short := fields[0] + " " + fields[1][:min(len(fields[1]), 12)] + "..."
	if len(fields) > 2 {
		short += " " + strings.Join(fields[2:], " ")
	}
	return short
}

// shellQuote writes a value as one word of a POSIX shell.
func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }

func showS3Env(w io.Writer, s protocol.Service) error {
	if s.Endpoint == "" || s.AccessKey == nil || s.AccessKey.ID == "" || s.AccessKey.Secret == "" {
		return fmt.Errorf("the S3 service did not supply its endpoint and key pair")
	}
	bundle := rootca.FedoraBundle
	_, err := os.Stat(bundle)
	if os.IsNotExist(err) {
		bundle = rootca.DebianBundle
		_, err = os.Stat(bundle)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, `unset AWS_SESSION_TOKEN AWS_PROFILE AWS_ENDPOINT_URL_S3
export AWS_ENDPOINT_URL=%s
export AWS_REGION='us-east-1'
export AWS_ACCESS_KEY_ID=%s
export AWS_SECRET_ACCESS_KEY=%s
export AWS_CA_BUNDLE=%s
`, shellQuote(s.Endpoint), shellQuote(s.AccessKey.ID), shellQuote(s.AccessKey.Secret), shellQuote(bundle))
	return err
}
