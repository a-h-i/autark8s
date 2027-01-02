// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/tests/cluster"
)

func node(rv, ready, boot, version string) string {
	return fmt.Sprintf(`{"metadata":{"name":"worker","uid":"original","resourceVersion":%q},"status":{"nodeInfo":{"bootID":%q,"osImage":"Talos (%s)"},"conditions":[{"type":"Ready","status":%q,"lastTransitionTime":"2027-01-02T10:01:00Z"}]}}`, rv, boot, version, ready)
}

func start(t *testing.T) *cluster.NodeWatch {
	t.Helper()
	w, err := cluster.StartNodes(`{"metadata":{"resourceVersion":"one"},"items":[`+node("one", "True", "old", "v1")+"]}", []string{"worker"}, "v1")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestResumeAndStopAtMarker(t *testing.T) {
	var tries int
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		tries++
		q := r.URL.Query()
		if q.Get("allowWatchBookmarks") != "true" || q.Get("watch") != "true" {
			t.Error("wrong watch request")
		}
		if tries == 1 {
			if q.Get("resourceVersion") != "one" {
				t.Error("not at list version")
			}
			fmt.Fprintln(out, `{"type":"BOOKMARK","object":{"metadata":{"resourceVersion":"quiet"}}}`)
			return
		}
		if q.Get("resourceVersion") != "quiet" {
			t.Error("lost bookmark")
		}
		switch tries {
		case 2:
			out.WriteHeader(504)
		case 3:
			fmt.Fprintln(out, `{"type":"ERROR","object":{"code":504}}`)
		case 4:
			fmt.Fprint(out, `{"type":"MOD`)
		default:
			for _, n := range []string{node("down", "False", "old", "v1"), node("marker", "True", "new", "v2"), node("late", "False", "new", "v2")} {
				fmt.Fprintf(out, `{"type":"MODIFIED","object":%s}`+"\n", n)
			}
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	w := start(t)
	s := stream{running: func() bool { return true }, client: server.Client(), url: server.URL, log: io.Discard, end: "marker"}
	if err := s.watch(ctx, w, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := w.Finish("marker", "v2"); err != nil {
		t.Fatal(err)
	}
	if len(w.Outages) != 1 || w.Outages[0].Node != "worker" {
		t.Fatal(w.Outages)
	}
}

func TestCannotResumeLostHistoryOrWaitForever(t *testing.T) {
	for _, code := range []int{410, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) { out.WriteHeader(code) }))
		s := stream{running: func() bool { return true }, client: server.Client(), url: server.URL, log: io.Discard}
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		err := s.watch(ctx, start(t), time.Millisecond)
		server.Close()
		cancel()
		if code == 410 && (err == nil || !strings.Contains(err.Error(), "expired")) || code == 503 && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("status %d: %v", code, err)
		}
	}
}

func TestDeadProxyFailsInsteadOfReconnecting(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	s := stream{running: func() bool { return false }, client: http.DefaultClient, url: "http://127.0.0.1:0"}
	err := s.watch(ctx, start(t), time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "kubectl proxy exited") {
		t.Fatal(err)
	}
}

func TestRetryMarkerAfterLostReply(t *testing.T) {
	s := stream{running: func() bool { return true }}
	attempts := 0
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := s.markUntil(ctx, time.Millisecond, func() (string, error) {
		attempts++
		if attempts == 1 {
			return "", io.ErrUnexpectedEOF
		}
		return "written", nil
	})
	if err != nil || !s.reached("written") || attempts != 2 {
		t.Fatal(err, attempts)
	}
}
