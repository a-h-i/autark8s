// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"context"
	"net/http"
	"net/url"
)

// Record pairs a full name without a trailing dot with one IPv4 address.
type Record struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// RecordList holds the visible addresses of a namespace.
type RecordList struct {
	Records []Record `json:"records"`
}

// RecordChange gives the full name even when nothing changed, and the addresses removed.
type RecordChange struct {
	Name    string   `json:"name"`
	Removed []string `json:"removed,omitempty"`
	Changed bool     `json:"changed"`
}

// RecordSpec is the IPv4 address to add.
type RecordSpec struct {
	Address string `json:"address"`
}

// RecordsPath names the collection of a namespace's A records.
func RecordsPath(namespace string) string { return NamespacePath(namespace) + "/records" }

// RecordPath names a record relative to the suffix or in full.
func RecordPath(namespace, name string) string {
	return RecordsPath(namespace) + "/" + url.PathEscape(name)
}

// Records lists the addresses served by the namespace, excluding service names.
func (c *EngineClient) Records(ctx context.Context, namespace string) ([]Record, error) {
	var out RecordList
	err := c.socket.do(ctx, http.MethodGet, RecordsPath(namespace), nil, &out)
	return out.Records, err
}

// AddRecord keeps an existing address and refuses a different one.
func (c *EngineClient) AddRecord(ctx context.Context, namespace, name, address string) (RecordChange, error) {
	var out RecordChange
	err := c.socket.do(ctx, http.MethodPut, RecordPath(namespace, name), RecordSpec{Address: address}, &out)
	return out, err
}

// RemoveRecord removes every address of a name and leaves other record types alone.
func (c *EngineClient) RemoveRecord(ctx context.Context, namespace, name string) (RecordChange, error) {
	var out RecordChange
	err := c.socket.do(ctx, http.MethodDelete, RecordPath(namespace, name), nil, &out)
	return out, err
}
