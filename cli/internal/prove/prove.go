// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package prove proves, by reading a host or a cluster and changing nothing, that it works as the topology says.
package prove

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

//go:embed mirror.sh
var mirrorScript string

//go:embed public-reply.sh
var publicReplyScript string

// Mirror proves that host keeps its system on its mirror; degraded, when not empty, is the system drive that was taken out.
func Mirror(ctx context.Context, env tool.Env, host topology.Host, degraded string, out, errOut io.Writer) error {
	return run(mirrorProof(ctx, env, host, degraded, ""), out, errOut)
}

// mirrorProof is the script on what the host's file states of its mirror.
func mirrorProof(ctx context.Context, env tool.Env, host topology.Host, degraded, mode string) tool.Cmd {
	var storage topology.Storage
	if host.Storage != nil {
		storage = *host.Storage
	}
	array := storage.System.On
	drives := storage.Arrays[array].Drives
	args := []string{host.Name, degraded, mode, host.Address, array, strconv.Itoa(len(drives))}
	args = append(args, drives...)
	for _, group := range host.VolumeGroups {
		if storage.VolumeGroups[group].On == array {
			args = append(args, group)
		}
	}
	return env.With("SSH_OPTIONS", strings.Join(openssh.Options(), " ")).Bash(ctx, mirrorScript, args...)
}

// Stays judges the drive of host's mirror that stays when goes is taken out, while goes may still be in it.
type Stays struct {
	Passed bool `json:"passed"`
	// Boot says that the drive has the system, and can't start the host for want of a boot loader.
	Boot bool `json:"boot"`
	// Said is the proof's last line, without its FAIL.
	Said string `json:"said"`
}

// ErrNoAnswer says that the host took too long to answer, as one does whose drive never answers.
var ErrNoAnswer = errors.New("no answer in time")

// MirrorStays asks the proof about the drive that stays when goes is taken out.
func MirrorStays(ctx context.Context, env tool.Env, host topology.Host, goes string) (Stays, error) {
	return judge(ctx, env, host, goes, "stays")
}

// MirrorFills asks the proof about the drive that filled is copied from. What only filled holds is passed over.
func MirrorFills(ctx context.Context, env tool.Env, host topology.Host, filled string) (Stays, error) {
	return judge(ctx, env, host, filled, "fill")
}

func judge(ctx context.Context, env tool.Env, host topology.Host, goes, mode string) (Stays, error) {
	var out bytes.Buffer
	err := run(mirrorProof(ctx, env, host, goes, mode), &out, &out)
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) || ctx.Err() != nil {
		return Stays{}, errors.Join(err, ctx.Err())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	said := strings.TrimPrefix(lines[len(lines)-1], "FAIL: ")
	if exit != nil && exit.ExitCode() == 3 {
		return Stays{}, fmt.Errorf("%s: %w", said, ErrNoAnswer)
	}
	return Stays{Passed: err == nil && said == "PASS", Boot: exit != nil && exit.ExitCode() == 2, Said: said}, nil
}

// PublicReply proves that hostname's public address answers on the node NIC, through the cluster that kubeconfig and
// talosconfig reach.
func PublicReply(ctx context.Context, env tool.Env, kubeconfig, talosconfig, hostname string, out, errOut io.Writer) error {
	env = env.With("KUBECONFIG", kubeconfig).With("TALOSCONFIG", talosconfig)
	return run(env.Bash(ctx, publicReplyScript, hostname), out, errOut)
}

// run runs a proof; one that fails returns its bare *exec.ExitError, having printed why.
func run(cmd tool.Cmd, out, errOut io.Writer) error {
	cmd.Stdout, cmd.Stderr = out, errOut
	return cmd.Run()
}
