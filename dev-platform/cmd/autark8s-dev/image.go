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
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "autark8s-dev", "images")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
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
		return saveImage(dir, "", pin, cachedImage{}, f)
	}
	client := http.Client{Timeout: 30 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return errors.New("unsafe or excessive redirects")
		}
		return nil
	}}
	return download(ctx, &client, dir, source, pin, stderr)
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return "", wrongUse("give a valid HTTPS image URL")
	}
	req.Header.Set("Accept-Encoding", "identity")
	index := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(source))))
	old, cached := readIndex(index, pin)
	if cached != "" {
		if old.ETag != "" {
			req.Header.Set("If-None-Match", old.ETag)
		}
		if old.Modified != "" {
			req.Header.Set("If-Modified-Since", old.Modified)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var network *net.OpError
		if cached != "" && errors.As(err, &network) {
			fmt.Fprintln(stderr, "The image site is unreachable. Using the cached image.")
			return old.verify(cached, pin)
		}
		return "", fmt.Errorf("cannot download the image from %s", req.URL.Hostname())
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
	return saveImage(dir, index, pin, cachedImage{ETag: resp.Header.Get("ETag"), Modified: resp.Header.Get("Last-Modified")}, resp.Body)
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
	if index == "" {
		return path, nil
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
