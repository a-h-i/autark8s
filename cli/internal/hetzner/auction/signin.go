// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func (w *watcher) listen() func() {
	l, err := w.Listen("tcp", "127.0.0.1:47615")
	if err != nil {
		w.warn("cannot hear the userscript on 127.0.0.1:47615: %v", err)
		return func() {}
	}
	var clients sync.WaitGroup
	server := http.Server{
		Handler: http.HandlerFunc(w.receive), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 8192,
		ErrorLog: log.New(io.Discard, "", 0),
		ConnState: func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				clients.Add(1)
			case http.StateClosed:
				clients.Done()
			}
		},
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(l) }()
	return func() {
		server.Close()
		if err := <-done; err != http.ErrServerClosed {
			w.warn("userscript listener: %v", err)
		}
		clients.Wait()
	}
}

func (w *watcher) receive(dst http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		dst.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 33))
	word := strings.TrimSpace(string(data))
	if r.URL.Path != "/" || err != nil || len(data) > 32 || (word != "signed-in" && word != "signed-out") {
		dst.WriteHeader(http.StatusBadRequest)
		return
	}
	w.statusMu.Lock()
	defer w.statusMu.Unlock()
	if err := saveStatus(w.dir, word); err != nil {
		dst.WriteHeader(http.StatusInternalServerError)
		return
	}
	dst.WriteHeader(http.StatusNoContent)
}

func saveStatus(dir, word string) error {
	tmp, err := os.CreateTemp(dir, ".sign-in-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = fmt.Fprintln(tmp, word)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "robot-sign-in"))
}

// An invalid saved word can still establish silence from its modification time.
func (w *watcher) problem(now time.Time) (string, error) {
	f, err := os.Open(filepath.Join(w.dir, "robot-sign-in"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(f, 33))
	if err != nil {
		return "", err
	}
	word := strings.TrimSpace(string(b))
	if len(b) > 32 || (word != "signed-in" && word != "signed-out") {
		err = fmt.Errorf("invalid robot-sign-in status")
		word = ""
	}
	const quiet = 15 * time.Minute
	at := info.ModTime()
	if now.Sub(w.started) >= quiet && now.Sub(at) >= quiet {
		return "no word from the userscript for 15 minutes", err
	}
	if word == "signed-out" && !at.Before(w.started.Add(-quiet)) {
		return "Robot signed you out", nil
	}
	return "", err
}

func (w *watcher) remind(ctx context.Context) {
	now := w.Now()
	problem, err := w.problem(now)
	if os.IsNotExist(err) {
		w.statusFault = ""
		w.lastReminder = time.Time{}
		return
	}
	if err != nil {
		if err.Error() != w.statusFault {
			w.warn("cannot read Robot status: %v", err)
			w.statusFault = err.Error()
		}
		if problem == "" {
			return
		}
	} else {
		w.statusFault = ""
	}
	if problem == "" {
		if !w.lastReminder.IsZero() {
			fmt.Fprintln(w.out, "signed in to Robot again")
		}
		w.lastReminder = time.Time{}
		return
	}
	if !w.lastReminder.IsZero() && now.Sub(w.lastReminder) < 30*time.Minute {
		return
	}
	label := "SIGNED OUT"
	if err != nil {
		label = "SIGN-IN UNKNOWN"
	}
	fmt.Fprintf(w.out, "%s: %s. Opening Robot to sign in.\n", label, problem)
	w.log("%s %s", label, problem)
	w.notify(ctx, []string{"https://robot.hetzner.com/server"}, "signed-out", 2)
	w.lastReminder = w.Now()
}
