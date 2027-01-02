// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
)

type cloud struct {
	labels       map[string]string
	absent       bool
	sets         map[key]rrset
	mode, status string
}

func newCloud() *cloud {
	c := &cloud{sets: map[key]rrset{}, mode: "primary", status: "ok"}
	c.put(rrset{Name: "@", Type: "SOA", Records: []record{{Value: "ns.example.com. hostmaster.example.com. 1 2 3 4 5"}}})
	c.put(rrset{Name: "@", Type: "NS", Records: []record{{Value: "ns.example.com."}}})
	return c
}

func (c *cloud) put(r rrset) {
	if r.Protection.Change == nil {
		r.Protection.Change = new(bool)
	}
	c.sets[key{r.Name, r.Type}] = r
}

func (c *cloud) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	c.serve(w, req)
	return w.Result(), nil
}

func (c *cloud) serve(w http.ResponseWriter, req *http.Request) {
	if req.Header.Get("Authorization") != "Bearer fixture" {
		w.WriteHeader(401)
		return
	}
	path := strings.TrimPrefix(strings.TrimPrefix(req.URL.Path, "/v1/zones"), "/")
	if path == "" && req.Method == "POST" {
		var z zone
		if c.absent && json.NewDecoder(req.Body).Decode(&z) == nil && z.Name == testZone && z.Mode == "primary" {
			c.absent = false
			c.labels = z.Labels
			fmt.Fprint(w, `{"action":{"id":1,"status":"success"}}`)
			return
		}
		w.WriteHeader(409)
		return
	}
	if c.absent {
		w.WriteHeader(404)
		return
	}
	if strings.Contains(req.URL.EscapedPath(), "%2A") {
		w.WriteHeader(404)
		return
	}
	if path == "7/actions" {
		fmt.Fprint(w, `{"actions":[{"id":42,"status":"success"}]}`)
		return
	}
	if path == "7" && req.Method == "DELETE" {
		*c = *newCloud()
		c.absent = true
		fmt.Fprint(w, `{"action":{"id":2,"status":"success"}}`)
		return
	}
	if path == testZone && req.Method == "GET" {
		_ = json.NewEncoder(w).Encode(map[string]any{"zone": map[string]any{"id": 7, "name": testZone, "mode": c.mode, "status": c.status, "ttl": 3600, "labels": c.labels}})
		return
	}
	if path == "7/rrsets" && req.Method == "GET" {
		n, _ := strconv.Atoi(req.URL.Query().Get("page"))
		size, _ := strconv.Atoi(req.URL.Query().Get("per_page"))
		if n < 1 || size < 1 || size > 50 {
			w.WriteHeader(400)
			return
		}
		var all []rrset
		for _, r := range c.sets {
			all = append(all, r)
		}
		slices.SortFunc(all, func(a, b rrset) int { return strings.Compare(a.Name+"/"+a.Type, b.Name+"/"+b.Type) })
		last := (len(all) + size - 1) / size
		var next any
		if n < last {
			next = n + 1
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"rrsets": all[(n-1)*size : min(n*size, len(all))], "meta": map[string]any{"pagination": map[string]any{"page": n, "per_page": size, "next_page": next, "last_page": last, "total_entries": len(all)}}})
		return
	}
	if !strings.HasPrefix(path, "7/rrsets") {
		w.WriteHeader(404)
		return
	}
	if strings.HasSuffix(path, "/actions/change_protection") {
		var body struct{ Change bool }
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		parts := strings.Split(path, "/")
		r, ok := c.sets[key{parts[2], parts[3]}]
		if !ok {
			w.WriteHeader(404)
			return
		}
		*r.Protection.Change = body.Change
		fmt.Fprint(w, `{"action":{"id":42,"status":"success"}}`)
		return
	}
	var body rrset
	if req.Method == "POST" {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
	}
	if path == "7/rrsets" {
		if body.TTL != nil && *body.TTL < 60 {
			w.WriteHeader(422)
			return
		}
		for k := range c.sets {
			if k.name != body.Name {
				continue
			}
			if k.kind != body.Type && (k.kind == "CNAME" || body.Type == "CNAME") {
				w.WriteHeader(422)
				return
			}
			if k.kind == body.Type {
				w.WriteHeader(409)
				return
			}
		}
		c.put(body)
	} else {
		parts := strings.Split(path, "/")
		k := key{parts[2], parts[3]}
		r, exists := c.sets[k]
		switch {
		case !exists:
			w.WriteHeader(404)
			return
		case req.Method == "GET":
			_ = json.NewEncoder(w).Encode(map[string]any{"rrset": r})
			return
		case *r.Protection.Change:
			w.WriteHeader(423)
			fmt.Fprint(w, `{"error":{"code":"protected"}}`)
			return
		case req.Method == "DELETE":
			delete(c.sets, k)
		case strings.HasSuffix(path, "/actions/set_records"):
			r.Records = body.Records
			c.put(r)
		case strings.HasSuffix(path, "/actions/change_ttl"):
			r.TTL = body.TTL
			c.put(r)
		default:
			w.WriteHeader(400)
			return
		}
	}
	w.WriteHeader(201)
	fmt.Fprint(w, `{"action":{"id":42,"status":"success"}}`)
}
