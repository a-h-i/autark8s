// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package prove proves, by reading a host or a cluster and changing nothing, that it works as the topology says.
package prove

import (
	"context"
	_ "embed"
	"io"
	"os/exec"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

//go:embed mirror.sh
var mirrorScript string

//go:embed public-reply.sh
var publicReplyScript string

// Mirror proves that host keeps its system on its mirror; degraded, when not empty, is the system drive that was taken out.
func Mirror(ctx context.Context, env tool.Env, host, degraded string, out, errOut io.Writer) error {
	env = env.In(env.Root()).With("SSH_OPTIONS", strings.Join(openssh.Options(), " "))
	return run(env.Bash(ctx, mirrorScript, host, degraded), out, errOut)
}

// PublicReply proves that hostname's public address answers on the node NIC, through the cluster that kubeconfig and
// talosconfig reach.
func PublicReply(ctx context.Context, env tool.Env, kubeconfig, talosconfig, hostname string, out, errOut io.Writer) error {
	env = env.With("KUBECONFIG", kubeconfig).With("TALOSCONFIG", talosconfig)
	return run(env.Bash(ctx, publicReplyScript, hostname), out, errOut)
}

// run runs a proof; one that fails returns its bare *exec.ExitError, having printed why.
func run(cmd *exec.Cmd, out, errOut io.Writer) error {
	cmd.Stdout, cmd.Stderr = out, errOut
	return cmd.Run()
}
