// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestCachedImage(t *testing.T) {
	dir := t.TempDir()
	const data = "the complete disk"
	short := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	long := fmt.Sprintf("%x", sha512.Sum512([]byte(data)))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == "v1" {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", "v1")
		fmt.Fprint(w, data)
	}))
	defer server.Close()
	client := server.Client()
	var notice strings.Builder
	get := func(pin string) (string, error) { return download(t.Context(), client, dir, server.URL, pin, &notice) }
	first, err := get(short)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := get(long); err != nil || again != first {
		t.Fatal(again, err)
	}
	if _, err := get(strings.Repeat("0", 64)); err == nil {
		t.Fatal("wrong pin passed")
	}
	if !strings.Contains(notice.String(), "Downloading the image from 127.0.0.1, 17 bytes") {
		t.Fatal(notice.String())
	}
	notice.Reset()
	if again, err := get(""); err != nil || again != first {
		t.Fatal(again, err)
	}
	if notice.Len() != 0 {
		t.Fatal(notice.String())
	}
	server.Close()
	if again, err := get(""); err != nil || again != first || !strings.Contains(notice.String(), "cached") {
		t.Fatal(again, err, notice.String())
	}
	if _, err := get(strings.Repeat("0", 128)); err == nil {
		t.Fatal("wrong offline pin passed")
	}
}

func TestIncompleteOrMismatchedDownloadLeavesNothing(t *testing.T) {
	for _, cut := range []bool{true, false} {
		dir := t.TempDir()
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if cut {
				w.Header().Set("Content-Length", "1000")
			}
			fmt.Fprint(w, "short")
		}))
		defer server.Close()
		pin := ""
		if !cut {
			pin = strings.Repeat("0", 64)
		}
		_, err := download(t.Context(), server.Client(), dir, server.URL, pin, io.Discard)
		if entries, _ := os.ReadDir(dir); err == nil || len(entries) > 0 {
			t.Fatal(entries, err)
		}
	}
}

func TestConcurrentDownloads(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "complete") }))
	defer server.Close()
	results := make(chan error, 4)
	for range 4 {
		go func() {
			path, err := download(t.Context(), server.Client(), dir, server.URL, "", io.Discard)
			if err == nil {
				if b, e := os.ReadFile(path); e != nil || string(b) != "complete" {
					err = fmt.Errorf("read %q: %v", b, e)
				}
			}
			results <- err
		}()
	}
	for range 4 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}

func TestUnframedImageNeedsAPin(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprint(buf, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\ncontent")
		buf.Flush()
	}))
	defer server.Close()
	if _, err := download(t.Context(), server.Client(), dir, server.URL, "", io.Discard); err == nil || !strings.Contains(err.Error(), "--image-checksum") {
		t.Fatal(err)
	}
	pin := fmt.Sprintf("%x", sha256.Sum256([]byte("content")))
	if _, err := download(t.Context(), server.Client(), dir, server.URL, pin, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestPinnedImageSkipsNetworkAndRejectsDamage(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "data") }))
	defer server.Close()
	get := func() (string, error) {
		return download(t.Context(), server.Client(), dir, server.URL, fmt.Sprintf("%x", sha256.Sum256([]byte("data"))), io.Discard)
	}
	path, err := get()
	if err != nil {
		t.Fatal(err)
	}
	server.CloseClientConnections()
	server.Client().Transport = &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		t.Error("unexpected request")
		return nil, fmt.Errorf("offline")
	}}
	if _, err := get(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := get(); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatal(err)
	}
}

func TestImageRejectsDowngradeAndErrorBody(t *testing.T) {
	for _, want := range []string{"HTTPS", "404"} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if want == "404" {
				http.Error(w, "error page", 404)
				return
			}
			http.Redirect(w, r, "http://127.0.0.1:1/image", 302)
		}))
		defer server.Close()
		dir := t.TempDir()
		_, err := download(t.Context(), server.Client(), dir, server.URL, "", io.Discard)
		if entries, _ := os.ReadDir(dir); err == nil || !strings.Contains(err.Error(), want) || len(entries) != 0 {
			t.Fatal(err, entries)
		}
	}
}

func TestPinnedLocalImageKeepsItsPath(t *testing.T) {
	path := t.TempDir() + "/disk"
	data := []byte("disk content")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	pin := fmt.Sprintf("%x", sha256.Sum256(data))
	if got, err := imagePath(t.Context(), path, pin, io.Discard); err != nil || got != path {
		t.Fatal(got, err)
	}
	if _, err := imagePath(t.Context(), path, strings.Repeat("0", 64), io.Discard); err == nil {
		t.Fatal("wrong pin passed")
	}
}

type pacedImage time.Duration

func (delay pacedImage) RoundTrip(req *http.Request) (*http.Response, error) {
	r, w := io.Pipe()
	go func() {
		defer w.Close()
		for range 4 {
			select {
			case <-req.Context().Done():
				w.CloseWithError(req.Context().Err())
				return
			case <-time.After(time.Duration(delay)):
				if _, err := io.WriteString(w, "data"); err != nil {
					return
				}
			}
		}
	}()
	return &http.Response{StatusCode: 200, Body: r, ContentLength: 16}, nil
}

func TestDownloadStalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		client := &http.Client{Transport: pacedImage(2 * time.Minute)}
		_, err := download(t.Context(), client, dir, "https://example.org/image", "", io.Discard)
		if entries, _ := os.ReadDir(dir); err == nil || !strings.Contains(err.Error(), "no download progress") || len(entries) != 0 {
			t.Fatal(err, entries)
		}
	})
}

func TestSlowDownloadKeepsMoving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &http.Client{Transport: pacedImage(30 * time.Second)}
		if _, err := download(t.Context(), client, t.TempDir(), "https://example.org/image", "", io.Discard); err != nil {
			t.Fatal(err)
		}
	})
}

func TestACertificateFailureIsToldWithoutTheQueryDespiteTheCache(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "data") }))
	defer server.Close()
	source := server.URL + "/image?signature=secret"
	if _, err := download(t.Context(), server.Client(), dir, source, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	untrusting := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: x509.NewCertPool()}}}
	path, err := download(t.Context(), untrusting, dir, source, "", io.Discard)
	if err == nil || !strings.Contains(err.Error(), server.Listener.Addr().(*net.TCPAddr).IP.String()) || !strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "secret") {
		t.Fatal(path, err)
	}
}

func TestAnImageIsKeptUntilTheSiteSaysItChanged(t *testing.T) {
	dir := t.TempDir()
	const modified = "Mon, 28 Dec 2026 10:00:00 GMT"
	var changed atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if changed.Load() {
			fmt.Fprint(w, "new data")
			return
		}
		if r.Header.Get("If-Modified-Since") == modified {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Last-Modified", modified)
		fmt.Fprint(w, "data")
	}))
	defer server.Close()
	var notice strings.Builder
	get := func() string {
		t.Helper()
		notice.Reset()
		path, err := download(t.Context(), server.Client(), dir, server.URL, "", &notice)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	first := get()
	if again := get(); again != first || notice.Len() != 0 {
		t.Errorf("unchanged: %s after %s, saying %q", again, first, notice.String())
	}
	changed.Store(true)
	if data, err := os.ReadFile(get()); err != nil || string(data) != "new data" {
		t.Errorf("changed: %q, %v", data, err)
	}
}
