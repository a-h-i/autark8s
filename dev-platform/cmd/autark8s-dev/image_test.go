// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
	server.Close()
	if again, err := get(long); err != nil || again != first || !strings.Contains(notice.String(), "cached") {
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
