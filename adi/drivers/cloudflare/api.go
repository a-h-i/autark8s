// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/a-h-i/autark8s/adi/sdk"
)

const baseURL = "https://api.cloudflare.com/client/v4"

// pageSize is the page the driver lists: more than a zone holds on any plan but Enterprise.
const pageSize = 5000

// api calls Cloudflare's API with a token.
type api struct {
	http  *http.Client
	token string
	agent string
	// page is how many records one call lists.
	page int
}

// zone is a zone as Cloudflare lists it.
type zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// caaData and srvData are the parts of a CAA and an SRV record.
type (
	caaData struct {
		Flags uint8  `json:"flags"`
		Tag   string `json:"tag"`
		Value string `json:"value"`
	}
	srvData struct {
		Priority uint16 `json:"priority"`
		Weight   uint16 `json:"weight"`
		Port     uint16 `json:"port"`
		Target   string `json:"target"`
	}
)

// content is a record's value, in the fields its type has.
type content struct {
	Content  string  `json:"content,omitempty"`
	Priority *uint16 `json:"priority,omitempty"`
	Data     any     `json:"data,omitempty"`
}

// record is a record as Cloudflare lists it.
type record struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Type     string          `json:"type"`
	TTL      uint32          `json:"ttl"`
	Proxied  bool            `json:"proxied"`
	Content  string          `json:"content"`
	Priority uint16          `json:"priority"`
	Data     json.RawMessage `json:"data"`
	Meta     struct {
		ReadOnly bool `json:"read_only"`
	} `json:"meta"`
}

// batch is the changes of one request, which Cloudflare makes in the order of the fields.
type batch struct {
	Deletes []deletion `json:"deletes,omitempty"`
	Patches []patch    `json:"patches,omitempty"`
	Posts   []post     `json:"posts,omitempty"`
}

type deletion struct {
	ID string `json:"id"`
}

// patch changes a record's value, its TTL or both, and leaves its other fields.
type patch struct {
	ID  string `json:"id"`
	TTL uint32 `json:"ttl,omitempty"`
	content
}

type post struct {
	Name string `json:"name"`
	Type string `json:"type"`
	TTL  uint32 `json:"ttl"`
	// Proxied is for a record that joins a proxied set.
	Proxied bool `json:"proxied,omitempty"`
	content
}

func (b batch) size() int { return len(b.Deletes) + len(b.Patches) + len(b.Posts) }

// find gives the zone of a name.
func (a api) find(ctx context.Context, name string) (zone, error) {
	var zones []zone
	about, err := a.call(ctx, http.MethodGet, "/zones?"+url.Values{"name": {name}}.Encode(), nil, &zones)
	if err == nil {
		err = about.whole(len(zones))
	}
	if err != nil {
		return zone{}, failed(err, "finding the zone %s", name)
	}
	switch len(zones) {
	case 0:
		return zone{}, sdk.Errorf(sdk.NotFound, "the token sees no zone %s at Cloudflare: the zone does not exist, or the token lacks Zone Read on it", name)
	case 1:
		return zones[0], nil
	}
	return zone{}, sdk.Errorf(sdk.Conflict, "the token sees %d zones %s, in several accounts: give it one zone", len(zones), name)
}

// list gives every record of a zone.
func (a api) list(ctx context.Context, z zone) ([]record, error) {
	var records []record
	for page := 1; ; page++ {
		query := url.Values{"per_page": {strconv.Itoa(a.page)}, "page": {strconv.Itoa(page)}}
		var listed []record
		about, err := a.call(ctx, http.MethodGet, "/zones/"+z.ID+"/dns_records?"+query.Encode(), nil, &listed)
		if err == nil {
			err = about.whole(len(listed))
		}
		if err != nil {
			return nil, failed(err, "listing the records of %s", z.Name)
		}
		records = append(records, listed...)
		if len(listed) < about.PerPage {
			return records, nil
		}
	}
}

// about is what Cloudflare says of a page. It also gives a total, which lags behind the records by minutes.
type about struct {
	Count   *int `json:"count"`
	PerPage int  `json:"per_page"`
}

// whole fails unless a page has as many items as Cloudflare says.
func (a about) whole(listed int) error {
	switch {
	case a.Count == nil || a.PerPage < 1:
		return errors.New("the answer lacks the count of what it lists")
	case listed != *a.Count:
		return lost{fmt.Errorf("the answer lists %d of %d", listed, *a.Count)}
	}
	return nil
}

func (a api) send(ctx context.Context, z zone, b batch) error {
	_, err := a.call(ctx, http.MethodPost, "/zones/"+z.ID+"/dns_records/batch", b, nil)
	return err
}

// call makes one request, and gives what Cloudflare says of the page a list is. Its error is a *refusal when Cloudflare answered.
func (a api) call(ctx context.Context, method, path string, body, result any) (page about, err error) {
	var sent io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return about{}, err
		}
		sent = bytes.NewReader(text)
	}
	request, err := http.NewRequestWithContext(ctx, method, baseURL+path, sent)
	if err != nil {
		return about{}, err
	}
	request.Header.Set("Authorization", "Bearer "+a.token)
	request.Header.Set("User-Agent", a.agent)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := a.http.Do(request)
	if err != nil {
		return about{}, lost{err}
	}
	defer func() { _ = response.Body.Close() }()
	text, cut := io.ReadAll(response.Body)
	var answer struct {
		Success bool            `json:"success"`
		Errors  []reason        `json:"errors"`
		Result  json.RawMessage `json:"result"`
		Info    about           `json:"result_info"`
	}
	malformed := json.Unmarshal(text, &answer)
	if response.StatusCode != http.StatusOK || len(answer.Errors) > 0 {
		return about{}, &refusal{status: response.StatusCode, reasons: answer.Errors, wait: response.Header.Get("Retry-After")}
	}
	switch {
	case cut != nil:
		return about{}, lost{cut}
	case malformed == nil && !answer.Success:
		malformed = errors.New("it does not say success")
	case malformed == nil && result != nil && (answer.Result == nil || string(answer.Result) == "null"):
		malformed = errors.New("it has no result")
	case malformed == nil && result != nil:
		malformed = json.Unmarshal(answer.Result, result)
	}
	if malformed == nil {
		return answer.Info, nil
	}
	malformed = fmt.Errorf("the answer is not Cloudflare's: %w", malformed)
	if method != http.MethodGet {
		// The change may have been made.
		return about{}, lost{malformed}
	}
	return about{}, malformed
}
