// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	feedURL  = "https://www.hetzner.com/_resources/app/data/app/live_data_sb.json"
	maxBytes = 16 << 20
)

type listing struct {
	ID    int64    `json:"id"`
	CPU   string   `json:"cpu"`
	RAM   int      `json:"ram"`
	DDR   int      `json:"ddr"`
	ECC   bool     `json:"ecc"`
	DC    string   `json:"dc"`
	NVMe  []int    `json:"nvme"`
	SATA  []int    `json:"sata"`
	HDD   []int    `json:"hdd"`
	GPU   bool     `json:"gpu"`
	Price float64  `json:"price"`
	Disks []string `json:"-"`
}

type prices struct{ Monthly struct{ EUR *float64 } }

type row struct {
	ID       int64
	Hardware struct {
		CPU struct{ Name string }
		RAM struct {
			Size int
			ECC  bool
		}
		Storage struct {
			Disks   []string
			Details *struct{ NVMe, SATA, HDD []int }
		}
	}
	Prices, IPPrices prices
	Details          struct {
		Datacenter            struct{ Name string }
		Description, Specials []string
	}
}

var ddrPattern = regexp.MustCompile(`DDR([0-9])`)

func (r row) listing() (listing, error) {
	h, d := r.Hardware, r.Details
	s := listing{
		ID: r.ID, CPU: h.CPU.Name, RAM: h.RAM.Size, ECC: h.RAM.ECC,
		DC: d.Datacenter.Name, DDR: 4, Disks: h.Storage.Disks,
		GPU: slices.Contains(d.Specials, "GPU"),
	}
	if r.ID <= 0 {
		return s, fmt.Errorf("missing or invalid listing ID")
	}
	if strings.TrimSpace(s.CPU) == "" || strings.TrimSpace(s.DC) == "" || s.RAM <= 0 || s.Disks == nil || h.Storage.Details == nil || d.Description == nil {
		return s, fmt.Errorf("incomplete CPU, RAM, storage, description or datacenter for #%d", s.ID)
	}
	p, ip := r.Prices.Monthly.EUR, r.IPPrices.Monthly.EUR
	if p == nil || ip == nil || *p <= 0 || *ip < 0 || !finite(*p+*ip) {
		return s, fmt.Errorf("invalid monthly EUR or IPv4 price for #%d", s.ID)
	}
	s.Price = *p + *ip
	for _, line := range d.Description {
		if match := ddrPattern.FindStringSubmatch(line); match != nil {
			s.DDR = int(match[1][0] - '0')
			break
		}
	}
	disks := h.Storage.Details
	s.NVMe = append([]int{}, disks.NVMe...)
	s.SATA = append([]int{}, disks.SATA...)
	s.HDD = append([]int{}, disks.HDD...)
	return s, nil
}

func decodeFeed(data []byte) ([]listing, error) {
	var feed struct{ Server json.RawMessage }
	if len(data) > maxBytes || !utf8.Valid(data) {
		return nil, fmt.Errorf("feed must be UTF-8 within 16 MiB")
	}
	if err := json.Unmarshal(data, &feed); err != nil {
		return nil, err
	}
	if len(feed.Server) == 0 || feed.Server[0] != '[' {
		return nil, fmt.Errorf("missing server list")
	}
	seen := make(map[int64]bool)
	var rows []listing
	decoder := json.NewDecoder(bytes.NewReader(feed.Server))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	for decoder.More() {
		var r row
		if err := decoder.Decode(&r); err != nil {
			return nil, err
		}
		s, err := r.listing()
		if err != nil {
			return nil, err
		}
		if seen[s.ID] {
			return nil, fmt.Errorf("duplicate listing ID %d", s.ID)
		}
		seen[s.ID] = true
		rows = append(rows, s)
	}
	return rows, nil
}

type snapshot struct {
	rows  []listing
	stamp time.Time
	tries int
}

func fetch(ctx context.Context, client *http.Client) (snapshot, error) {
	var result snapshot
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", directory)
	resp, err := client.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("auction feed HTTP %d", resp.StatusCode)
	}
	result.stamp, err = http.ParseTime(resp.Header.Get("Last-Modified"))
	if err != nil {
		return result, fmt.Errorf("missing or invalid Last-Modified: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return result, err
	}
	result.rows, err = decodeFeed(data)
	return result, err
}
