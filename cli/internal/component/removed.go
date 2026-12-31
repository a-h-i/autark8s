// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

// Fact is what a project states in place of a component that left the catalogue.
type Fact int

const (
	// DNS is the project's dns.
	DNS Fact = iota + 1
	// Ingest is the project's observability.ingest.
	Ingest
	// Signals is a cluster's telemetry.signals.
	Signals
	// SelfSigned is a cluster's certificates.issuers entry for selfsigned.
	SelfSigned
	// Stack is the LGTM of the cluster that observability.ingest names.
	Stack
)

var removed = map[string]Fact{
	"infra:external-dns:route53":    DNS,
	"infra:external-dns:azure-dns":  DNS,
	"infra:cert-manager:route53":    DNS,
	"infra:cert-manager:azure-dns":  DNS,
	"infra:alloy:write-local":       Ingest,
	"infra:alloy:write-remote":      Ingest,
	"infra:alloy:traces":            Signals,
	"infra:cert-manager:selfsigned": SelfSigned,
	"app:lgtm":                      Stack,
}

// Removed is the fact a project states in place of the component, when the component left the catalogue.
func Removed(name string) (Fact, bool) {
	f, ok := removed[name]
	return f, ok
}
