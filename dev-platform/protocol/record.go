// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"context"
	"net/http"
	"net/url"
)

type Record struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type RecordList struct {
	Records []Record `json:"records"`
}

type RecordChange struct {
	Changed bool `json:"changed"`
}

type RecordSpec struct {
	Address string `json:"address"`
}

func RecordsPath(namespace string) string { return NamespacePath(namespace) + "/records" }

func RecordPath(namespace, name string) string {
	return RecordsPath(namespace) + "/" + url.PathEscape(name)
}

func (c *EngineClient) Records(ctx context.Context, namespace string) ([]Record, error) {
	var out RecordList
	err := c.socket.do(ctx, http.MethodGet, RecordsPath(namespace), nil, &out)
	return out.Records, err
}

func (c *EngineClient) AddRecord(ctx context.Context, namespace, name, address string) (RecordChange, error) {
	var out RecordChange
	err := c.socket.do(ctx, http.MethodPut, RecordPath(namespace, name), RecordSpec{Address: address}, &out)
	return out, err
}

func (c *EngineClient) RemoveRecord(ctx context.Context, namespace, name string) (RecordChange, error) {
	var out RecordChange
	err := c.socket.do(ctx, http.MethodDelete, RecordPath(namespace, name), nil, &out)
	return out, err
}
