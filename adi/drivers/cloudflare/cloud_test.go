// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cloudflare

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	goodToken = "sentinel-token"
	// quota and batchLimit are those of a Free zone.
	quota      = 200
	batchLimit = 200
)

// cloud is the part of Cloudflare the driver calls, at the level of HTTP.
type cloud struct {
	mu    sync.Mutex
	zones []*fakeZone
	// readOnly is a token without DNS Edit.
	readOnly bool
	// counted is the total the lists give.
	counted int
	// page is the most records in one answer.
	page int
	made int
	// refuse answers every call, unless it gives nil.
	refuse func(*http.Request) *http.Response
	// beforeBatch runs once, before a batch.
	beforeBatch func()
	// loseAnswers is how many batches are made and then answered with an HTTP 502.
	loseAnswers int
	// batches are those sent, as the driver wrote them.
	batches []batch
	calls   int
}

type fakeZone struct {
	id, name string
	records  []*fakeRecord
}

// fakeRecord is a record with every field that Cloudflare keeps and the tests read.
type fakeRecord struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Type     string          `json:"type"`
	TTL      uint32          `json:"ttl"`
	Proxied  bool            `json:"proxied"`
	Content  string          `json:"content"`
	Priority *uint16         `json:"priority,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Comment  string          `json:"comment,omitempty"`
	Tags     []string        `json:"tags"`
	Meta     map[string]bool `json:"meta"`
}

func newCloud(names ...string) *cloud {
	c := &cloud{page: pageSize}
	for _, name := range names {
		c.zones = append(c.zones, &fakeZone{id: c.id(), name: name})
	}
	return c
}

func (c *cloud) id() string {
	c.made++
	return fmt.Sprintf("%032x", c.made)
}

// put adds a record that someone else made.
func (c *cloud) put(r fakeRecord) *fakeRecord {
	r.ID = c.id()
	if r.TTL == 0 || r.Proxied {
		r.TTL = auto
	}
	c.zones[0].records = append(c.zones[0].records, &r)
	return &r
}

// get gives the records of a name and type, in the order they were made.
func (c *cloud) get(name, kind string) []*fakeRecord {
	var found []*fakeRecord
	for _, r := range c.zones[0].records {
		if r.Name == name && r.Type == kind {
			found = append(found, r)
		}
	}
	return found
}

func answer(status int, body any) *http.Response {
	text, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(text))}
}

func refuseWith(status, code int, message string) *http.Response {
	return answer(status, map[string]any{"success": false, "errors": []map[string]any{{"code": code, "message": message}}, "messages": []any{}, "result": nil})
}

// accept answers with a page of count items.
func accept(result any, count, perPage, total int) *http.Response {
	return answer(http.StatusOK, map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": result, "result_info": map[string]any{"count": count, "per_page": perPage, "total_count": total}})
}

func (c *cloud) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.refuse != nil {
		if response := c.refuse(request); response != nil {
			return response, nil
		}
	}
	if request.Header.Get("Authorization") != "Bearer "+goodToken {
		return refuseWith(http.StatusForbidden, 9109, "Invalid access token"), nil
	}
	path, query := strings.TrimPrefix(request.URL.String(), baseURL), request.URL.Query()
	path, _, _ = strings.Cut(path, "?")
	if path == "/zones" {
		found := []zone{}
		for _, z := range c.zones {
			if z.name == query.Get("name") {
				found = append(found, zone{ID: z.id, Name: z.name})
			}
		}
		return accept(found, len(found), 20, len(found)), nil
	}
	for _, z := range c.zones {
		switch request.Method + " " + path {
		case "GET /zones/" + z.id + "/dns_records":
			return c.list(z, query.Get("page"), query.Get("per_page")), nil
		case "GET /zones/" + z.id + "/dns_records/usage":
			return accept(map[string]int{"record_quota": quota, "record_usage": len(z.records)}, 0, 0, 0), nil
		case "POST /zones/" + z.id + "/dns_records/batch":
			text, err := io.ReadAll(request.Body)
			if err != nil {
				return nil, err
			}
			return c.batch(z, text), nil
		}
	}
	return refuseWith(http.StatusNotFound, 7003, "Could not route to "+path), nil
}

func (c *cloud) list(z *fakeZone, page, size string) *http.Response {
	number, _ := strconv.Atoi(page)
	most, _ := strconv.Atoi(size)
	most = min(most, c.page)
	pages := slices.Collect(slices.Chunk(z.records, most))
	if number > len(pages) {
		return accept([]any{}, 0, most, c.counted)
	}
	return accept(pages[number-1], len(pages[number-1]), most, c.counted)
}

func (c *cloud) batch(z *fakeZone, text []byte) *http.Response {
	var sent batch
	// fields are the same batch, with what each operation names.
	var fields struct {
		Patches []map[string]json.RawMessage `json:"patches"`
		Posts   []fakeRecord                 `json:"posts"`
	}
	if json.Unmarshal(text, &sent) != nil || json.Unmarshal(text, &fields) != nil {
		return refuseWith(http.StatusBadRequest, 9207, "Request body is invalid")
	}
	if c.readOnly {
		return refuseWith(http.StatusForbidden, 10000, "Authentication error")
	}
	c.batches = append(c.batches, sent)
	if before := c.beforeBatch; before != nil {
		c.beforeBatch = nil
		before()
	}
	if sent.size() > batchLimit {
		return refuseWith(http.StatusBadRequest, 1057, fmt.Sprintf("batch size surpasses max batch size of %d", batchLimit))
	}
	next := make([]*fakeRecord, 0, len(z.records))
	for _, r := range z.records {
		held := *r
		next = append(next, &held)
	}
	at := func(id string) int { return slices.IndexFunc(next, func(r *fakeRecord) bool { return r.ID == id }) }
	for _, d := range sent.Deletes {
		i := at(d.ID)
		if i < 0 {
			return refuseWith(http.StatusNotFound, missingRecord, "Record ID "+d.ID+" does not exist.")
		}
		if next[i].Meta["read_only"] {
			return refuseWith(http.StatusBadRequest, lockedRecord, "This record is managed by Email Routing. Disable Email Routing to modify or remove this record.")
		}
		next = slices.Delete(next, i, i+1)
	}
	for i, p := range sent.Patches {
		found := at(p.ID)
		if found < 0 {
			return refuseWith(http.StatusNotFound, missingRecord, "Record ID "+p.ID+" does not exist.")
		}
		r := next[found]
		if r.Meta["read_only"] {
			return refuseWith(http.StatusBadRequest, lockedRecord, "This record is managed by Email Routing. Disable Email Routing to modify or remove this record.")
		}
		changed, err := json.Marshal(fields.Patches[i])
		if err != nil || json.Unmarshal(changed, r) != nil {
			return refuseWith(http.StatusBadRequest, 9207, "Request body is invalid")
		}
		if refused := check(z, next, r); refused != nil {
			return refused
		}
	}
	for i := range fields.Posts {
		r := fields.Posts[i]
		r.ID = c.id()
		next = append(next, &r)
		if len(next) > quota {
			return refuseWith(http.StatusBadRequest, zoneFull, "Record quota exceeded.")
		}
		if refused := check(z, next, &r); refused != nil {
			return refused
		}
	}
	// The count lags behind the records.
	c.counted = len(z.records)
	z.records = next
	if c.loseAnswers > 0 {
		c.loseAnswers--
		return &http.Response{StatusCode: http.StatusBadGateway, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("<html>bad gateway</html>"))}
	}
	return accept(map[string]any{}, 0, 0, 0)
}

// check refuses a record that the others don't allow, and writes it as Cloudflare keeps it.
func check(z *fakeZone, all []*fakeRecord, r *fakeRecord) *http.Response {
	if r.Name != z.name && !strings.HasSuffix(r.Name, "."+z.name) {
		return refuseWith(http.StatusBadRequest, 9000, "DNS name is invalid.")
	}
	if (r.Type == "CAA" || r.Type == "SRV") && r.Data == nil {
		return refuseWith(http.StatusBadRequest, 9101, r.Type+" records need data")
	}
	said := fmt.Sprintf("failed to POST record with name %s. and type %s. The error was: ", r.Name, r.Type)
	switch {
	case r.Proxied:
		r.TTL = auto
	case r.TTL != auto && (r.TTL < 60 || r.TTL > 86400):
		return refuseWith(http.StatusBadRequest, 9021, said+"TTL must be between 60 and 86400 seconds, or 1 for Automatic.")
	}
	switch r.Type {
	case "CAA":
		r.Content = "0 see data"
	case "SRV":
		r.Content = "0\t0\tsee.data"
	case "TXT":
		text, whole := unquote(r.Content)
		if !whole {
			return refuseWith(http.StatusBadRequest, 9000, "TXT content is invalid.")
		}
		var parts []string
		for part := range slices.Chunk([]byte(text), 255) {
			parts = append(parts, quote(string(part)))
		}
		r.Content = strings.Join(parts, " ")
	}
	addresses := []string{"A", "AAAA", "CNAME"}
	for _, other := range all {
		if other == r || other.ID == r.ID || other.Name != r.Name {
			continue
		}
		switch {
		case r.Type == "CNAME" && slices.Contains(addresses, other.Type):
			return refuseWith(http.StatusBadRequest, besideAddress, said+"An A, AAAA, or CNAME record with that host already exists.")
		case other.Type == "CNAME" && slices.Contains(addresses, r.Type):
			return refuseWith(http.StatusBadRequest, besideCNAME, said+"A CNAME record with that host already exists.")
		case other.Type == r.Type && other.Content == r.Content && string(other.Data) == string(r.Data) && number(other.Priority) == number(r.Priority):
			return refuseWith(http.StatusBadRequest, identicalRecord, said+"An identical record already exists.")
		}
	}
	return nil
}

func number(n *uint16) uint16 {
	if n == nil {
		return 0
	}
	return *n
}
