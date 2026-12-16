// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Containers runs the services' containers: rootless, each as a unit of the user's
// systemd session. A failure is a *protocol.Error that says what to do next.
type Containers interface {
	// Present says whether an image is in the user's image store.
	Present(ctx context.Context, image string) (bool, error)
	// Pull fetches an image into the user's image store.
	Pull(ctx context.Context, image string) error
	// Check runs a container to its end, with no network, and fails with its output when it fails.
	Check(ctx context.Context, c Container) error
	// Start runs a container as a unit; a failed unit of that name is forgotten first.
	Start(ctx context.Context, unit string, c Container) error
	// Stop stops a unit and its container, and forgets it.
	Stop(ctx context.Context, unit string) error
	// Reload sends a running unit's container SIGHUP.
	Reload(ctx context.Context, unit string) error
	// States reads each unit's state now; a unit systemd does not hold is stopped.
	States(ctx context.Context, units []string) (map[string]protocol.ServiceState, error)
}

// Container is what a service's container runs: an image of the user's store, folders of the workstation mounted in
// it, its environment, and its command, its entry point first. The environment carries no secret: Podman and systemd
// show it.
type Container struct {
	Image   string
	Mounts  []Mount
	Env     []string
	Command []string
	// Capabilities are the capabilities it keeps, such as NET_BIND_SERVICE.
	Capabilities []string
	// Network is a network of its own, and Joins the unit whose container's network it shares; with neither it is on the
	// workstation's.
	Network *OwnNetwork
	Joins   string
}

// OwnNetwork is a container's own network: the ports of the workstation that each reach the container's port of the
// same number, over TCP, and over UDP too for those of UDP.
type OwnNetwork struct {
	TCP, UDP []netip.AddrPort
	// Outward has the container look names up at the workstation's resolver, as one that calls the internet does.
	Outward bool
}

// The addresses of a container's own network: its own, the way out, and the one whose port 53 is the workstation's
// resolver. They are link-local, whatever the workstation's addresses are.
const (
	ownAddress  = "169.254.2.1"
	ownGateway  = "169.254.2.2"
	ownResolver = "169.254.2.3"
)

// Mount is a folder of the workstation in a container.
type Mount struct {
	Host     string
	Path     string
	ReadOnly bool
}

// serviceUnit is the unit of a namespace's service of a kind; its container has the same name without the suffix.
func serviceUnit(namespace string, kind protocol.ServiceKind) string {
	return "autark8s-dev-" + string(kind) + "-" + namespace + ".service"
}

// Podman runs containers with Podman, as transient units of the user's systemd session, with each container's ID in a
// file of Runtime.
type Podman struct{ Runtime string }

// networkOptions put a container on the workstation's network, on its own, which pasta makes, or on another unit's. The
// resolver of a network of its own, and of those that join it, is that network's loopback unless it is outward: what
// answers there is in it.
func networkOptions(c Container) []string {
	switch {
	case c.Joins != "":
		return []string{"--network=container:" + strings.TrimSuffix(c.Joins, ".service")}
	case c.Network == nil:
		return []string{"--network=host"}
	}
	resolver := "127.0.0.1"
	if c.Network.Outward {
		resolver = ownResolver
	}
	args := []string{"--network=pasta:--address," + ownAddress + ",--netmask,16,--gateway," + ownGateway + ",--dns-forward," + ownResolver +
		",--dns-host," + dnsForwarder.String(), "--dns=" + resolver, "--dns-search=."}
	for _, at := range c.Network.TCP {
		args = append(args, fmt.Sprintf("--publish=%s:%d/tcp", at, at.Port()))
	}
	for _, at := range c.Network.UDP {
		args = append(args, fmt.Sprintf("--publish=%s:%d/udp", at, at.Port()))
	}
	return args
}

// restartOptions have systemd start a container that failed again, after 2 seconds, up to five times a minute. One that
// joins another's network is removed with that one, so it is started again whatever its end, for as long as the other
// takes to come back, with delays that grow to 30 seconds.
func restartOptions(c Container) []string {
	if c.Joins != "" {
		return []string{"--property=Restart=always", "--property=RestartSec=2", "--property=RestartSteps=5", "--property=RestartMaxDelaySec=30",
			"--property=StartLimitIntervalSec=0", "--property=After=" + c.Joins}
	}
	return []string{"--property=Restart=on-failure", "--property=RestartSec=2", "--property=StartLimitIntervalSec=60", "--property=StartLimitBurst=5"}
}

// containerOptions confine a container: the user as its root, no capabilities but those it names, no new privileges, a read-only root, an image only from the
// user's store, and each mounted folder labelled for this container alone.
func containerOptions(c Container) []string {
	args := []string{"--user=0:0", "--read-only", "--cap-drop=all", "--security-opt=no-new-privileges", "--pull=never"}
	for _, capability := range c.Capabilities {
		args = append(args, "--cap-add="+capability)
	}
	for _, m := range c.Mounts {
		options := "Z"
		if m.ReadOnly {
			options = "ro,Z"
		}
		args = append(args, "--volume="+m.Host+":"+m.Path+":"+options)
	}
	for _, variable := range c.Env {
		args = append(args, "--env="+variable)
	}
	return append(args, "--entrypoint="+c.Command[0], c.Image)
}

func podman(ctx context.Context, args ...string) (string, error) {
	path, err := exec.LookPath("podman")
	if err != nil {
		return "", fail(protocol.CodeUnsupported, "Podman is not installed: podman is not on the PATH (install the package podman)")
	}
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (Podman) Present(ctx context.Context, image string) (bool, error) {
	out, err := podman(ctx, "image", "exists", image)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false, nil
	case errors.As(err, &exit):
		return false, fail(protocol.CodeInternal, "podman image exists %s: %v: %s", image, err, out)
	}
	return false, err
}

func (Podman) Pull(ctx context.Context, image string) error {
	out, err := podman(ctx, "pull", "--quiet", image)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fail(protocol.CodeUnavailable, "the image %s is not on this workstation and could not be pulled: %s", image, lastLine(out))
	}
	return err
}

func (Podman) Check(ctx context.Context, c Container) error {
	args := append([]string{"run", "--rm", "--network=none"}, containerOptions(c)...)
	out, err := podman(ctx, append(args, c.Command[1:]...)...)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fail(protocol.CodeInternal, "%s refused the configuration: %s", filepath.Base(c.Command[0]), out)
	}
	return err
}

// Start runs the container under conmon, which tells systemd once the container runs; the unit's end removes the
// container, and each that joined its network.
func (p Podman) Start(ctx context.Context, unit string, c Container) error {
	path, err := exec.LookPath("podman")
	if err != nil {
		return fail(protocol.CodeUnsupported, "Podman is not installed: podman is not on the PATH (install the package podman)")
	}
	name := strings.TrimSuffix(unit, ".service")
	cid := filepath.Join(p.Runtime, name+".cid")
	remove := fmt.Sprintf("%s rm --force --depend --ignore --volumes --cidfile=%s", path, cid)
	_ = systemctl(ctx, "reset-failed", unit)
	args := append([]string{"--user", "--quiet", "--unit=" + unit, "--description=A service of the autark8s dev platform",
		"--property=Type=notify", "--property=NotifyAccess=all", "--property=KillMode=mixed", "--property=Delegate=yes",
		"--property=TimeoutStopSec=20", "--property=ExecStop=" + remove, "--property=ExecStopPost=-" + remove},
		restartOptions(c)...)
	args = append(args, "--", path, "run", "--name="+name, "--cidfile="+cid, "--replace", "--rm", "--cgroups=split", "--sdnotify=conmon",
		"--detach", "--log-driver=passthrough")
	args = append(append(args, networkOptions(c)...), containerOptions(c)...)
	args = append(args, c.Command[1:]...)
	if out, err := exec.CommandContext(ctx, "systemd-run", args...).CombinedOutput(); err != nil {
		return fail(protocol.CodeInternal, "systemd-run could not start %s: %v: %s (journalctl --user -u %s says more)",
			unit, err, strings.TrimSpace(string(out)), unit)
	}
	return nil
}

func (Podman) Stop(ctx context.Context, unit string) error {
	return Systemd{}.Kill(ctx, unit)
}

func (Podman) Reload(ctx context.Context, unit string) error {
	out, err := podman(ctx, "kill", "--signal=HUP", strings.TrimSuffix(unit, ".service"))
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fail(protocol.CodeInternal, "podman kill --signal=HUP %s: %s", strings.TrimSuffix(unit, ".service"), out)
	}
	return err
}

func (Podman) States(ctx context.Context, units []string) (map[string]protocol.ServiceState, error) {
	vms, err := Systemd{}.States(ctx, units)
	if err != nil {
		return nil, err
	}
	states := make(map[string]protocol.ServiceState, len(vms))
	for unit, state := range vms {
		states[unit] = protocol.ServiceState(state)
	}
	return states, nil
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
