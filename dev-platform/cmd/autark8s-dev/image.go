// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type cachedImage struct {
	SHA256, SHA512, ETag, Modified string
}

func (c cachedImage) matches(pin string) bool {
	return pin == "" || pin == c.SHA256 || pin == c.SHA512
}

func imagePath(ctx context.Context, source, pin string, stderr io.Writer) (string, error) {
	pin = strings.ToLower(pin)
	if pin != "" {
		if _, err := hex.DecodeString(pin); err != nil || (len(pin) != 64 && len(pin) != 128) {
			return "", wrongUse("--image-checksum needs 64 or 128 hexadecimal digits")
		}
	}
	remote := strings.HasPrefix(source, "https://")
	if !remote && strings.Contains(source, "://") {
		return "", wrongUse("give a local path or an HTTPS URL for --image")
	}
	if !remote && pin == "" {
		return filepath.Abs(source)
	}
	if !remote {
		f, err := os.OpenFile(source, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return "", err
		}
		defer f.Close()
		if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
			return "", wrongUse("give a regular image file")
		}
		var actual cachedImage
		if err := actual.copy(io.Discard, f); err != nil {
			return "", err
		}
		if !actual.matches(pin) {
			return "", errors.New("the image does not match --image-checksum")
		}
		return filepath.Abs(source)
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "autark8s-dev", "images")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return download(ctx, http.DefaultClient, dir, source, pin, stderr)
}

const idleLimit = time.Minute

type imageReader struct {
	io.Reader
	timer *time.Timer
}

func (r imageReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.timer.Reset(idleLimit)
	}
	return n, err
}

func readIndex(index, pin string) (cachedImage, string) {
	raw, err := os.ReadFile(index)
	var c cachedImage
	if err != nil || json.Unmarshal(raw, &c) != nil || !c.matches(pin) || len(c.SHA256) != 64 {
		return cachedImage{}, ""
	}
	if _, err := hex.DecodeString(c.SHA256); err != nil {
		return cachedImage{}, ""
	}
	path := filepath.Join(filepath.Dir(index), c.SHA256)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return cachedImage{}, ""
	}
	return c, path
}

func (c cachedImage) verify(path, pin string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	var actual cachedImage
	if err := actual.copy(io.Discard, file); err != nil {
		return "", err
	}
	if actual.SHA256 != c.SHA256 || !actual.matches(pin) {
		return "", fmt.Errorf("cached image %s is damaged: remove it and retry", path)
	}
	return path, nil
}

func download(ctx context.Context, client *http.Client, dir, source, pin string, stderr io.Writer) (string, error) {
	transfer, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(transfer, http.MethodGet, source, nil)
	if err != nil {
		return "", wrongUse("give a valid HTTPS image URL")
	}
	req.Header.Set("Accept-Encoding", "identity")
	index := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(source))))
	old, cached := readIndex(index, pin)
	if cached != "" {
		if pin != "" {
			return old.verify(cached, pin)
		}
		if old.ETag != "" {
			req.Header.Set("If-None-Match", old.ETag)
		}
		if old.Modified != "" {
			req.Header.Set("If-Modified-Since", old.Modified)
		}
	}
	secure := *client
	secure.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("redirect requires HTTPS")
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}
	timer := time.AfterFunc(idleLimit, func() { cancel(errors.New("no download progress for one minute")) })
	defer timer.Stop()
	resp, err := secure.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var network *net.OpError
		if cached != "" && errors.As(err, &network) {
			fmt.Fprintln(stderr, "The image site is unreachable. Using the cached image.")
			return old.verify(cached, pin)
		}
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			err = requestErr.Err
		}
		if transfer.Err() != nil {
			err = context.Cause(transfer)
		}
		return "", fmt.Errorf("cannot download the image from %s: %w", req.URL.Hostname(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && cached != "" {
		return old.verify(cached, pin)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("image download returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength < 0 && len(resp.TransferEncoding) == 0 && resp.ProtoMajor == 1 && pin == "" {
		return "", wrongUse("cannot tell whether the download is complete: give --image-checksum")
	}
	fmt.Fprintf(stderr, "Downloading the image from %s", req.URL.Hostname())
	if resp.ContentLength >= 1<<20 {
		fmt.Fprintf(stderr, ", %.0f MiB", float64(resp.ContentLength)/(1<<20))
	} else if resp.ContentLength >= 0 {
		fmt.Fprintf(stderr, ", %d bytes", resp.ContentLength)
	}
	fmt.Fprintln(stderr)
	path, err := saveImage(dir, index, pin, cachedImage{ETag: resp.Header.Get("ETag"), Modified: resp.Header.Get("Last-Modified")}, imageReader{resp.Body, timer})
	if err != nil && transfer.Err() != nil {
		return "", context.Cause(transfer)
	}
	return path, err
}

// Publish complete content before replacing the URL index, keeping earlier versions for concurrent readers.
func saveImage(dir, index, pin string, entry cachedImage, body io.Reader) (string, error) {
	tmp, err := os.CreateTemp(dir, "image-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	err = entry.copy(tmp, body)
	closed := tmp.Close()
	if err != nil {
		return "", err
	}
	if closed != nil {
		return "", closed
	}
	if !entry.matches(pin) {
		return "", errors.New("the image does not match --image-checksum")
	}
	path := filepath.Join(dir, entry.SHA256)
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	meta, err := os.CreateTemp(dir, "index-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(meta.Name())
	err = json.NewEncoder(meta).Encode(entry)
	closed = meta.Close()
	if err != nil {
		return "", err
	}
	if closed != nil {
		return "", closed
	}
	return path, os.Rename(meta.Name(), index)
}

func (c *cachedImage) copy(dst io.Writer, body io.Reader) error {
	short, long := sha256.New(), sha512.New()
	n, err := io.Copy(io.MultiWriter(dst, short, long), body)
	if err != nil {
		return fmt.Errorf("incomplete image: %w", err)
	}
	if n == 0 {
		return errors.New("the image is empty")
	}
	c.SHA256 = hex.EncodeToString(short.Sum(nil))
	c.SHA512 = hex.EncodeToString(long.Sum(nil))
	return nil
}
