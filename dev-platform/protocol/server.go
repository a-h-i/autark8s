// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"time"
)

// The bounds of a server's request.
const (
	MaxServerName = 63
	MaxSSHKeys    = 16
)

// StopLimit is how long the engine waits for a server's guest to shut down before it cuts the power.
const StopLimit = 30 * time.Second

// DriveType is how a drive shows itself to the guest.
type DriveType string

const (
	// DriveNVMe: an NVMe drive.
	DriveNVMe DriveType = "nvme"
	// DriveSSD: a SATA drive that is not rotational.
	DriveSSD DriveType = "ssd"
	// DriveHDD: a SATA drive that spins.
	DriveHDD DriveType = "hdd"
)

// Drive is one of a server's drives, a sparse file. The first holds the base OS image.
type Drive struct {
	Type        DriveType `json:"type"`
	CapacityGiB int       `json:"capacity_gib"`
	// Model is what the guest reads as the drive's model, on a server made from version 0.1.0's flags; QEMU's own when empty.
	Model string `json:"model,omitempty"`
	// Serial is what the guest reads as the drive's serial.
	Serial string `json:"serial"`
}

// Hardware is what a server has: what its description ordered, and the serials and MAC address the engine made.
type Hardware struct {
	// CPU is the CPU's model as a description names it; empty on a server made from version 0.1.0's flags.
	CPU string `json:"cpu,omitempty"`
	// CPUShown is the model name the guest reads; the workstation's own when empty.
	CPUShown       string  `json:"cpu_shown,omitempty"`
	Cores          int     `json:"cores"`
	ThreadsPerCore int     `json:"threads_per_core"`
	MemoryMiB      int     `json:"memory_mib"`
	Drives         []Drive `json:"drives"`
	// MAC is the uplink's MAC address.
	MAC string `json:"mac"`
}

// ServerOrder is what an order of a server chooses beside its hardware.
type ServerOrder struct {
	Namespace string `json:"namespace"`
	// Name is the person's name for the server, unique in its namespace, and the guest's hostname; optional.
	Name string `json:"name,omitempty"`
	// Image is the absolute path of the base OS image, qcow2 or raw, copied onto the first drive.
	Image string `json:"image"`
	// Address is the server's address on its namespace's network, in one of the namespace's ranges.
	Address netip.Addr `json:"address"`
	// Resolver is the DNS server the guest is given.
	Resolver netip.Addr `json:"resolver"`
	// SSHKeys are root's authorized public keys, one key per entry.
	SSHKeys []string `json:"ssh_keys"`
}

// ServerSpec is the body of POST /v1/servers. A request naming a server its namespace already holds with the same
// spec answers with that server, finishing its creation when it was cut off and starting it when it does not run.
type ServerSpec struct {
	ServerOrder
	// Description is the hardware as a buyer orders it, a JSON document that follows server.schema.json.
	Description json.RawMessage `json:"description"`
}

// ServerState says how far a server's creation or removal has come. A client accepts a state it does not know.
type ServerState string

const (
	// ServerCreating: the server is recorded and its drives, firmware variables or uplink are not all made yet.
	ServerCreating ServerState = "creating"
	// ServerCreated: everything the server needs was made once.
	ServerCreated ServerState = "created"
	// ServerRemoving: the server's removal began and has not ended.
	ServerRemoving ServerState = "removing"
)

// VMState is what systemd shows of a server's VM at the time of asking. A client accepts a state it does not know.
type VMState string

const (
	VMRunning  VMState = "running"
	VMStopped  VMState = "stopped"
	VMFailed   VMState = "failed"
	VMStarting VMState = "starting"
	VMStopping VMState = "stopping"
)

// ConsoleFile is the serial output kept in the server folder across boots.
const ConsoleFile = "console.log"

// Server is a local VM that stands in for a provider's dedicated server.
type Server struct {
	// ID is the server's provider ID, such as srv-7f3a.
	ID string `json:"id"`
	ServerOrder
	Hardware
	// Gateway is the namespace's gateway on the server's range, with the range's prefix length.
	Gateway netip.Prefix `json:"gateway"`
	State   ServerState  `json:"state"`
	VM      VMState      `json:"vm"`
	// Unit is the user unit of systemd that runs the VM while it runs.
	Unit string `json:"unit"`
	// Uplink is the name of the server's tap inside its namespace's network.
	Uplink string `json:"uplink"`
	// Files is the folder of the server's drives, firmware variables, seed drive and console.
	Files string `json:"files"`
	// VSwitches are the IDs of the vSwitches the server is attached to.
	VSwitches []string `json:"vswitches"`
}

// ServerList is the answer to GET /v1/servers.
type ServerList struct {
	Servers []Server `json:"servers"`
}

// ServersPath is the path of every server; ?namespace= keeps one namespace's.
const ServersPath = "/v1/servers"

// ServerPath is the path of a server.
func ServerPath(id string) string {
	return ServersPath + "/" + url.PathEscape(id)
}

// ServerStartPath is the path that starts a server's VM.
func ServerStartPath(id string) string {
	return ServerPath(id) + "/start"
}

// ServerStopPath is the path that stops a server's VM.
func ServerStopPath(id string) string {
	return ServerPath(id) + "/stop"
}

// ServerResetPath is the path that resets a server's VM without asking its guest.
func ServerResetPath(id string) string {
	return ServerPath(id) + "/reset"
}
