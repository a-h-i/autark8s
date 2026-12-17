// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/api/dns/v1"

	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	project  = "test-project"
	admin    = "admin@test-project.iam.gserviceaccount.com"
	pageSize = 30
)

// cloud is Google as its documentation describes it: the token endpoints, and Cloud DNS with one project.
type cloud struct {
	mu      sync.Mutex
	zones   map[string]*managedZone
	latency time.Duration
	// beforeWrite runs once, before the next call that changes something.
	beforeWrite func()
	// refuse answers a call in the cloud's place, unless it gives nil.
	refuse func(*http.Request) *http.Response
	// subjectTokens are the tokens the logins of external accounts sent.
	subjectTokens []string
	// mayImpersonate says whether an external account may act as a service account.
	mayImpersonate bool
	changes        int
}

type managedZone struct {
	*dns.ManagedZone
	sets   map[string]*dns.ResourceRecordSet
	policy *dns.GoogleIamV1Policy
	etag   int
}

func newCloud(names ...string) *cloud {
	c := &cloud{zones: map[string]*managedZone{}, mayImpersonate: true}
	for _, name := range names {
		c.addZone(resourceName(name), name)
	}
	return c
}

func (c *cloud) addZone(resource, name string) *managedZone {
	apex := name + "."
	zone := &managedZone{
		ManagedZone: &dns.ManagedZone{Name: resource, DnsName: apex, Visibility: "public", NameServers: []string{"ns-cloud-a1.googledomains.com.", "ns-cloud-a2.googledomains.com."}},
		sets:        map[string]*dns.ResourceRecordSet{},
		policy:      &dns.GoogleIamV1Policy{},
	}
	zone.put(&dns.ResourceRecordSet{Name: apex, Type: "NS", Ttl: 21600, Rrdatas: zone.NameServers})
	zone.put(&dns.ResourceRecordSet{Name: apex, Type: "SOA", Ttl: 21600, Rrdatas: []string{"ns-cloud-a1.googledomains.com. cloud-dns-hostmaster.google.com. 1 21600 3600 259200 300"}})
	c.zones[resource] = zone
	return zone
}

func (c *cloud) zone(name string) *managedZone { return c.zones[resourceName(name)] }

func keyOf(set *dns.ResourceRecordSet) string { return set.Name + "/" + set.Type }

func (z *managedZone) put(set *dns.ResourceRecordSet) { z.sets[keyOf(set)] = set }

func (c *cloud) driver() sdk.Driver { return driver("test", c) }

// answer is what a call fails with.
type answer struct {
	status  int
	reason  string
	message string
}

func (a answer) response() *http.Response {
	return reply(a.status, map[string]any{"error": map[string]any{
		"code": a.status, "message": a.message, "errors": []any{map[string]any{"reason": a.reason, "message": a.message, "domain": "global"}},
	}})
}

func reply(status int, body any) *http.Response {
	text, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(text))}
}

func (c *cloud) RoundTrip(request *http.Request) (*http.Response, error) {
	if c.latency > 0 {
		select {
		case <-request.Context().Done():
			return nil, request.Context().Err()
		case <-time.After(c.latency):
		}
	}
	var body []byte
	if request.Body != nil {
		body, _ = io.ReadAll(request.Body)
		_ = request.Body.Close()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refuse != nil {
		if response := c.refuse(request); response != nil {
			response.Request = request
			return response, nil
		}
	}
	response := c.route(request, body)
	response.Request = request
	return response, nil
}

func (c *cloud) route(request *http.Request, body []byte) *http.Response {
	switch request.URL.Host {
	case "oauth2.googleapis.com":
		return serviceAccountToken(body)
	case "sts.googleapis.com":
		form, _ := url.ParseQuery(string(body))
		c.subjectTokens = append(c.subjectTokens, form.Get("subject_token"))
		return reply(http.StatusOK, map[string]any{"access_token": admin, "token_type": "Bearer", "expires_in": 3600})
	case "iamcredentials.googleapis.com":
		if !c.mayImpersonate {
			return answer{http.StatusForbidden, "forbidden", "Permission 'iam.serviceAccounts.getAccessToken' denied on resource (or it may not exist)."}.response()
		}
		email := strings.TrimSuffix(request.URL.Path[strings.LastIndex(request.URL.Path, "/")+1:], ":generateAccessToken")
		return reply(http.StatusOK, map[string]any{"accessToken": email, "expireTime": time.Now().Add(time.Hour).Format(time.RFC3339)})
	}
	caller := strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")
	answered, failure := c.dns(request, caller, body)
	if failure != nil {
		return failure.response()
	}
	if answered == nil {
		return &http.Response{StatusCode: http.StatusNoContent, Header: http.Header{}, Body: http.NoBody}
	}
	return reply(http.StatusOK, answered)
}

// serviceAccountToken gives a service account its email as its access token.
func serviceAccountToken(body []byte) *http.Response {
	form, _ := url.ParseQuery(string(body))
	var claims struct {
		Iss string `json:"iss"`
	}
	if parts := strings.Split(form.Get("assertion"), "."); len(parts) == 3 {
		if text, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(text, &claims)
		}
	}
	return reply(http.StatusOK, map[string]any{"access_token": claims.Iss, "token_type": "Bearer", "expires_in": 3600})
}

func (c *cloud) dns(request *http.Request, caller string, body []byte) (any, *answer) {
	path := strings.TrimPrefix(request.URL.Path, "/dns/v1/projects/")
	if given, _, _ := strings.Cut(path, "/"); given != project {
		return nil, &answer{http.StatusNotFound, "notFound", "The 'parameters.project' resource named '" + given + "' does not exist."}
	}
	parts := strings.Split(strings.TrimPrefix(path, project+"/managedZones"), "/")
	if len(parts) == 1 {
		if caller != admin {
			return nil, forbidden()
		}
		if request.Method == http.MethodPost {
			return c.createZone(body)
		}
		return c.listZones(request.URL.Query().Get("dnsName")), nil
	}
	name, action, _ := strings.Cut(parts[1], ":")
	zone := c.zones[name]
	switch {
	case zone == nil && caller != admin:
		return nil, forbidden()
	case zone == nil:
		return nil, &answer{http.StatusNotFound, "notFound", "The 'parameters.managedZone' resource named '" + name + "' does not exist."}
	case action != "":
		if !zone.allows(caller, adminRole, "ManagedZone") {
			return nil, forbidden()
		}
		return c.iam(zone, action, body)
	case len(parts) == 2 && request.Method == http.MethodDelete:
		if !zone.allows(caller, adminRole, "ManagedZone") {
			return nil, forbidden()
		}
		return c.deleteZone(zone)
	case len(parts) == 3 && parts[2] == "changes":
		if !zone.allows(caller, adminRole, "Change") || !zone.allows(caller, adminRole, "ResourceRecordSet") {
			return nil, forbidden()
		}
		return c.change(zone, body)
	}
	if !zone.allows(caller, adminRole, "ManagedZone") && !zone.allows(caller, "roles/dns.reader", "ManagedZone") {
		return nil, forbidden()
	}
	if len(parts) == 2 {
		return zone.ManagedZone, nil
	}
	return zone.list(request.URL.Query()), nil
}

func forbidden() *answer { return &answer{http.StatusForbidden, "forbidden", "Forbidden"} }

// allows evaluates a role's bindings for a kind of resource, with the conditions the driver writes.
func (z *managedZone) allows(caller, role, kind string) bool {
	if caller == admin {
		return true
	}
	return slices.ContainsFunc(z.policy.Bindings, func(binding *dns.GoogleIamV1Binding) bool {
		if binding.Role != role || !slices.Contains(binding.Members, "serviceAccount:"+caller) {
			return false
		}
		if binding.Condition == nil {
			return true
		}
		switch binding.Condition.Expression {
		case "resource.type == 'dns.googleapis.com/ResourceRecordSet' || resource.type == 'dns.googleapis.com/Change'":
			return kind != "ManagedZone"
		case "resource.type != 'dns.googleapis.com/ResourceRecordSet'":
			return kind != "ResourceRecordSet"
		}
		panic("the fake can't evaluate " + binding.Condition.Expression)
	})
}

func (c *cloud) write() {
	if hook := c.beforeWrite; hook != nil {
		c.beforeWrite = nil
		hook()
	}
}

func (c *cloud) listZones(dnsName string) *dns.ManagedZonesListResponse {
	listed := &dns.ManagedZonesListResponse{}
	for _, name := range slices.Sorted(maps.Keys(c.zones)) {
		if zone := c.zones[name]; dnsName == "" || zone.DnsName == dnsName {
			listed.ManagedZones = append(listed.ManagedZones, zone.ManagedZone)
		}
	}
	return listed
}

func (c *cloud) createZone(body []byte) (any, *answer) {
	c.write()
	var wanted dns.ManagedZone
	if err := json.Unmarshal(body, &wanted); err != nil {
		panic(err)
	}
	if wanted.Name == "" || wanted.DnsName == "" || wanted.Description == "" {
		return nil, &answer{http.StatusBadRequest, "required", "A required field of 'entity.managedZone' is missing."}
	}
	if c.zones[wanted.Name] != nil {
		return nil, &answer{http.StatusConflict, "alreadyExists", "The resource 'entity.managedZone' named '" + wanted.Name + "' already exists"}
	}
	made := c.addZone(wanted.Name, strings.TrimSuffix(wanted.DnsName, "."))
	made.Description = wanted.Description
	return made.ManagedZone, nil
}

func (c *cloud) deleteZone(zone *managedZone) (any, *answer) {
	c.write()
	if len(zone.sets) > 2 {
		return nil, &answer{http.StatusBadRequest, "containerNotEmpty", "The resource named '" + zone.Name + "' cannot be deleted because it contains one or more 'resource records'."}
	}
	delete(c.zones, zone.Name)
	return nil, nil
}

func (z *managedZone) list(query url.Values) *dns.ResourceRecordSetsListResponse {
	var found []*dns.ResourceRecordSet
	for _, key := range slices.Sorted(maps.Keys(z.sets)) {
		set := z.sets[key]
		if (query.Get("name") == "" || set.Name == query.Get("name")) && (query.Get("type") == "" || set.Type == query.Get("type")) {
			found = append(found, set)
		}
	}
	from, _ := strconv.Atoi(query.Get("pageToken"))
	to := min(from+pageSize, len(found))
	listed := &dns.ResourceRecordSetsListResponse{Rrsets: found[min(from, to):to]}
	if to < len(found) {
		listed.NextPageToken = strconv.Itoa(to)
	}
	return listed
}

// change applies every addition and deletion, or none.
func (c *cloud) change(zone *managedZone, body []byte) (any, *answer) {
	c.write()
	var wanted dns.Change
	if err := json.Unmarshal(body, &wanted); err != nil {
		panic(err)
	}
	if len(wanted.Deletions) > maxDeletions {
		return nil, &answer{http.StatusForbidden, "quotaExceeded", "The change has too many deletions."}
	}
	after := maps.Clone(zone.sets)
	for _, set := range wanted.Deletions {
		existing := after[keyOf(set)]
		switch {
		case existing == nil:
			return nil, &answer{http.StatusNotFound, "notFound", fmt.Sprintf("The 'entity.change.deletions[%[1]s][%[2]s]' resource named '%[1]s (%[2]s)' does not exist.", set.Name, set.Type)}
		case existing.Ttl != set.Ttl || !slices.Equal(existing.Rrdatas, set.Rrdatas):
			return nil, &answer{http.StatusPreconditionFailed, "conditionNotMet", fmt.Sprintf("Precondition not met for 'entity.change.deletions[%s][%s]'", set.Name, set.Type)}
		}
		delete(after, keyOf(set))
	}
	for _, set := range wanted.Additions {
		if set.Type == "TXT" && slices.ContainsFunc(set.Rrdatas, hasLongString) {
			return nil, &answer{http.StatusBadRequest, "invalid", fmt.Sprintf("Invalid value for 'entity.change.additions[%s][%s].rrdata[0]'", set.Name, set.Type)}
		}
		if after[keyOf(set)] != nil {
			return nil, &answer{http.StatusConflict, "alreadyExists", fmt.Sprintf("The resource 'entity.change.additions[%[1]s][%[2]s]' named '%[1]s (%[2]s)' already exists", set.Name, set.Type)}
		}
		for _, other := range after {
			if other.Name == set.Name && (other.Type == "CNAME") != (set.Type == "CNAME") {
				return nil, &answer{http.StatusBadRequest, "cnameResourceRecordSetConflict", fmt.Sprintf("The resource record set 'entity.change.additions[%[1]s][%[2]s]' is invalid because the DNS name '%[1]s' has a resource record set of the type 'CNAME'. A DNS name may have either one CNAME resource record set or resource record sets of other types, but not both.", set.Name, set.Type)}
			}
		}
		after[keyOf(set)] = set
	}
	zone.sets = after
	c.changes++
	return &dns.Change{Id: strconv.Itoa(c.changes), Status: "pending", Additions: wanted.Additions, Deletions: wanted.Deletions}, nil
}

// hasLongString says whether a TXT record's data has a string over 255 bytes, which no TXT record can hold.
func hasLongString(data string) bool {
	return slices.ContainsFunc(fieldsOf(data), func(part string) bool { return len(textOf(part)) > 255 })
}

func (c *cloud) iam(zone *managedZone, action string, body []byte) (any, *answer) {
	if action == "getIamPolicy" {
		policy := *zone.policy
		policy.Etag = strconv.Itoa(zone.etag)
		return &policy, nil
	}
	c.write()
	var wanted dns.GoogleIamV1SetIamPolicyRequest
	if err := json.Unmarshal(body, &wanted); err != nil {
		panic(err)
	}
	if wanted.Policy.Etag != strconv.Itoa(zone.etag) {
		return nil, &answer{http.StatusInternalServerError, "backendError", "Internal error encountered."}
	}
	for _, binding := range wanted.Policy.Bindings {
		if binding.Condition != nil && wanted.Policy.Version != 3 {
			return nil, &answer{http.StatusBadRequest, "invalid", "A policy with conditions must have the version 3."}
		}
	}
	zone.setPolicy(wanted.Policy)
	return zone.policy, nil
}

func (z *managedZone) setPolicy(policy *dns.GoogleIamV1Policy) {
	z.policy = policy
	z.etag++
}

// bind adds a binding to the zone's policy, as someone else would.
func (z *managedZone) bind(role string, condition *dns.Expr, members ...string) {
	policy := *z.policy
	policy.Bindings = append(slices.Clone(policy.Bindings), &dns.GoogleIamV1Binding{Role: role, Condition: condition, Members: members})
	z.setPolicy(&policy)
}

var privateKey = sync.OnceValue(func() string {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
})
