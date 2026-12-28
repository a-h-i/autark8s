// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"errors"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
)

// MaxNamespaceName is the longest a namespace's name may be.
const MaxNamespaceName = 32

// EngineSocket is the socket the engine, autark8s-dev-engined, answers on in the user's session.
func EngineSocket() (string, error) {
	runtime := os.Getenv("XDG_RUNTIME_DIR")
	if runtime == "" {
		return "", errors.New("XDG_RUNTIME_DIR is not set: the engine's socket is in the runtime folder of your login session")
	}
	return filepath.Join(runtime, "autark8s-dev", "engine.sock"), nil
}

// NamespaceSpec is the body of PUT /v1/namespaces/{name}. A namespace that already holds every gateway it names
// answers as created, whatever other gateways it holds.
type NamespaceSpec struct {
	// Gateways are the namespace's gateway addresses with their prefix lengths, such as 198.51.100.1/24.
	Gateways []netip.Prefix `json:"gateways"`
}

// ProtocolVersion is the version of the engine's protocol, the number in its paths.
const ProtocolVersion = 1

// VersionPath is the path of the engine's version.
const VersionPath = "/v1/version"

// Version is the answer to GET /v1/version.
type Version struct {
	// Protocol is the protocol's version, ProtocolVersion.
	Protocol int `json:"protocol"`
	// Engine is the engine's build: its module version, or its commit.
	Engine string `json:"engine"`
}

// NamespaceState says how far a namespace's creation has come. A client accepts a state it does not know.
type NamespaceState string

const (
	// NamespaceCreating: the namespace is recorded, and its network and DNS service are still to be made, or made again.
	NamespaceCreating NamespaceState = "creating"
	// NamespaceCreated: the namespace's network was made once.
	NamespaceCreated NamespaceState = "created"
)

// Namespace is one environment, apart from every other, with a network of its own.
type Namespace struct {
	Name string `json:"name"`
	// Suffix is the domain every name of the namespace is under, and its first zone.
	Suffix   string         `json:"suffix"`
	Gateways []netip.Prefix `json:"gateways"`
	State    NamespaceState `json:"state"`
	// NetworkExists says whether the namespace's network is up now.
	NetworkExists bool `json:"network_exists"`
	// Warnings are the services that did not come up as the namespace's network was made.
	Warnings []ServiceWarning `json:"warnings,omitempty"`
}

// ServiceWarning says why a service's start failed while the request it was part of succeeded, and what to do.
type ServiceWarning struct {
	Kind    ServiceKind `json:"kind"`
	Message string      `json:"message"`
}

// NamespaceList is the answer to GET /v1/namespaces.
type NamespaceList struct {
	Namespaces []Namespace `json:"namespaces"`
}

// NamespacesPath is the path of every namespace.
const NamespacesPath = "/v1/namespaces"

// NamespacePath is the path of a namespace.
func NamespacePath(name string) string {
	return NamespacesPath + "/" + url.PathEscape(name)
}

// NamespaceNetworkPath is the path of a namespace's network.
func NamespaceNetworkPath(name string) string {
	return NamespacePath(name) + "/network"
}
