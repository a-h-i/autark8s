// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package protocol holds the dev platform's wire types: JSON over HTTP on Unix domain sockets, versioned by path.
package protocol

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
)

// NetSocket is the socket the network daemon, autark8s-dev-netd, answers on.
const NetSocket = "/run/autark8s-dev/net.sock"

// The bounds of what a request names.
const (
	// MaxLinks is how many links the network daemon makes on a workstation.
	MaxLinks  = 100
	MaxHostID = 999
	MinVLAN   = 4000
	MaxVLAN   = 4091
	// MaxGateways is how many gateways a namespace or a vSwitch has.
	MaxGateways = 16
	// MaxLinkGateways is how many gateways a link leads to: its namespace's and its vSwitches'.
	MaxLinkGateways = 256
	// WidestGateway is the shortest prefix length a gateway may have.
	WidestGateway = 20
)

// TopDomain is the top-level domain the platform's names are under.
const TopDomain = "internal"

// platformDomain is the domain every name of the platform is under.
const platformDomain = "autark8s." + TopDomain

// UserSuffix is the domain every name of a user's namespaces is under.
func UserSuffix(uid uint32) string { return "u" + formatUID(uid) + "." + platformDomain }

// NamespaceSuffix is the domain every name of a user's namespace is under; the namespace's name is one label of it.
func NamespaceSuffix(namespace string, uid uint32) string { return namespace + "." + UserSuffix(uid) }

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// IsLabel says whether a text is one label of a domain name: 1 to 63 lower-case letters, digits and hyphens, not
// starting or ending with a hyphen.
func IsLabel(text string) bool { return label.MatchString(text) }

// AllowedRanges returns the private ranges and the documentation ranges, the only addresses a namespace may use.
func AllowedRanges() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
	}
}

// LinkRange is the range the network daemon draws links' own addresses from: RFC 2544's, for tests of network devices,
// which AllowedRanges leaves out.
func LinkRange() netip.Prefix { return netip.MustParsePrefix("198.18.0.0/15") }

// LinkSpec is the body of PUT /v1/links/{namespace}, sent with the descriptor of the namespace's network namespace.
type LinkSpec struct {
	// Gateways are the gateways inside, with their prefix lengths, such as 198.51.100.1/24: the workstation reaches
	// their subnets through the link.
	Gateways []netip.Prefix `json:"gateways"`
	// Resolver is the namespace's DNS server, one of the gateways' addresses and a port, such as 198.51.100.1:10053. The
	// workstation sends it the names under the namespace's suffix.
	Resolver netip.AddrPort `json:"resolver"`
}

// Link is a namespace's link to the workstation.
type Link struct {
	Namespace string `json:"namespace"`
	// Name is the link's end on the workstation.
	Name string `json:"name"`
	// Workstation and Inside are the addresses of the link's two ends; the caller gives the inside one to its end.
	Workstation netip.Prefix `json:"workstation"`
	Inside      netip.Prefix `json:"inside"`
	// Suffix is the domain whose names the workstation sends to the resolver.
	Suffix string `json:"suffix"`
}

// LinkPath is the path of a namespace's link.
func LinkPath(namespace string) string { return "/v1/links/" + url.PathEscape(namespace) }

// ErrorCode says why a request was not carried out.
type ErrorCode string

const (
	// CodeInvalid: the request is malformed.
	CodeInvalid ErrorCode = "invalid"
	// CodeRefused: the request is outside what the daemon may do.
	CodeRefused ErrorCode = "refused"
	// CodeNotFound: the request names something that does not exist.
	CodeNotFound ErrorCode = "not_found"
	// CodeConflict: the workstation's state does not allow the request.
	CodeConflict ErrorCode = "conflict"
	// CodeUnsupported: the workstation lacks something the request needs, or runs something the daemon does not handle.
	CodeUnsupported ErrorCode = "unsupported"
	// CodeInternal: a step on the workstation failed.
	CodeInternal ErrorCode = "internal"
	// CodeUnavailable: a daemon the request needs cannot be reached.
	CodeUnavailable ErrorCode = "unavailable"
)

// ErrorSource names the daemon a failure comes from.
type ErrorSource string

const (
	// SourceEngine: the engine refused or failed the request itself.
	SourceEngine ErrorSource = "engine"
	// SourceNetd: the network daemon refused or failed a request the engine sent it, or cannot be reached.
	SourceNetd ErrorSource = "netd"
)

// Error is the error a daemon answers with.
type Error struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	// Source is set by the engine; the network daemon leaves it out.
	Source ErrorSource `json:"source,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Status is the HTTP status an error is sent with.
func (e *Error) Status() int {
	switch e.Code {
	case CodeInvalid:
		return http.StatusBadRequest
	case CodeRefused:
		return http.StatusForbidden
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict:
		return http.StatusConflict
	case CodeUnsupported:
		return http.StatusNotImplemented
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// ErrorBody is the JSON body of every answer that is not a success.
type ErrorBody struct {
	Error *Error `json:"error"`
}
