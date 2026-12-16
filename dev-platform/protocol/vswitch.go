// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"net/netip"
	"net/url"
)

// MaxVSwitchName is the longest a vSwitch's name may be.
const MaxVSwitchName = 63

// ProviderVSwitchSpec is the body of POST /v1/vswitches. A request naming a VLAN ID its namespace already holds with
// the same name and gateways answers with that vSwitch, finishing its creation when it was cut off.
type ProviderVSwitchSpec struct {
	Namespace string `json:"namespace"`
	// Name is the person's name for the vSwitch, unique in its namespace; optional.
	Name string `json:"name,omitempty"`
	// VLAN is the vSwitch's VLAN ID, MinVLAN to MaxVLAN, one vSwitch to each in a namespace.
	VLAN int `json:"vlan"`
	// Gateways are the vSwitch's subnets, each as the workstation's gateway on it with its prefix length.
	Gateways []netip.Prefix `json:"gateways"`
}

// VSwitchState says how far a vSwitch's creation or removal has come. A client accepts a state it does not know.
type VSwitchState string

const (
	// VSwitchCreating: the vSwitch is recorded and the network daemon has not yet made it.
	VSwitchCreating VSwitchState = "creating"
	// VSwitchCreated: the network daemon made the vSwitch once.
	VSwitchCreated VSwitchState = "created"
	// VSwitchRemoving: the vSwitch's removal began and has not ended.
	VSwitchRemoving VSwitchState = "removing"
)

// ProviderVSwitch is a provider's virtual switch: a VLAN on its namespace's network, with the workstation's gateway
// on each of its subnets.
type ProviderVSwitch struct {
	// ID is the vSwitch's provider ID, such as vsw-91c2.
	ID string `json:"id"`
	ProviderVSwitchSpec
	State VSwitchState `json:"state"`
	// Servers are the IDs of the servers attached to the vSwitch, whose uplinks carry its VLAN.
	Servers []string `json:"servers"`
	// Interface is the name of the vSwitch's VLAN interface inside its namespace's network, absent while the interface is not there.
	Interface string `json:"interface,omitempty"`
}

// ProviderVSwitchList is the answer to GET /v1/vswitches.
type ProviderVSwitchList struct {
	VSwitches []ProviderVSwitch `json:"vswitches"`
}

// ProviderVSwitchesPath is the path of every vSwitch; ?namespace= keeps one namespace's.
const ProviderVSwitchesPath = "/v1/vswitches"

// ProviderVSwitchPath is the path of a vSwitch.
func ProviderVSwitchPath(id string) string {
	return ProviderVSwitchesPath + "/" + url.PathEscape(id)
}

// AttachedServerPath is the path of a server's attachment to a vSwitch: PUT attaches it, DELETE detaches it.
func AttachedServerPath(vswitch, server string) string {
	return ProviderVSwitchPath(vswitch) + "/servers/" + url.PathEscape(server)
}
