// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/terminal"
)

func page(cpu string, id int64) string {
	model := cpu
	if vendor, tail, found := strings.Cut(cpu, " "); found && (vendor == "AMD" || vendor == "Intel") {
		model = strings.TrimLeft(tail, " ")
	}
	encoded := strings.ReplaceAll(url.QueryEscape(model), "+", "%20")
	target := "https://www.hetzner.com/sb/?freetext=" + strings.ReplaceAll(encoded, "%2F", "/")
	if id != 0 {
		target += fmt.Sprintf("#auction-watch-order=%d", id)
	}
	return target
}

func openPage(ctx context.Context, target string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return launch(ctx, 10*time.Second, opener, target)
}

// launch starts the opener and returns its failure within the wait. One that still runs after it has worked, and is left running.
func launch(ctx context.Context, wait time.Duration, opener, target string) error {
	cmd := exec.Command(opener, target)
	// A Ctrl+C that stops the watcher must not reach the browser.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

func sound(kind string) (string, string) {
	mac, linux := "Glass", "complete"
	if kind == "signed-out" {
		mac, linux = "Sosumi", "dialog-warning"
	}
	if runtime.GOOS == "darwin" {
		return "afplay", "/System/Library/Sounds/" + mac + ".aiff"
	}
	path := "/usr/share/sounds/freedesktop/stereo/" + linux + ".oga"
	if _, err := os.Stat(path); err == nil {
		for _, player := range []string{"pw-play", "paplay"} {
			if _, err := exec.LookPath(player); err == nil {
				return player, path
			}
		}
	}
	return "", ""
}

func player(out io.Writer) func(context.Context, string, int) error {
	return func(ctx context.Context, kind string, n int) error {
		name, path := sound(kind)
		if name == "" {
			_, err := io.WriteString(terminal.Raw(out), strings.Repeat("\a", n))
			return err
		}
		return playBatch(ctx, name, path, n)
	}
}

func playBatch(ctx context.Context, name, path string, n int) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var first error
	for range n {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := exec.CommandContext(ctx, name, path).Run(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (r *Runner) notify(ctx context.Context, pages []string, kind string, count int) {
	for _, target := range pages {
		if ctx.Err() != nil {
			return
		}
		if err := r.Open(ctx, target); err != nil && ctx.Err() == nil {
			r.warn("could not open browser: %v", err)
		}
	}
	if ctx.Err() == nil {
		if err := r.Play(ctx, kind, count); err != nil {
			r.warn("could not play sound: %v", err)
		}
	}
}
