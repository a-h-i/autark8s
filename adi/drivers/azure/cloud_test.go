// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"context"
	"encoding/base64"
	"io"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	azfake "github.com/Azure/azure-sdk-for-go/sdk/azcore/fake"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2"
	rolesfake "github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2/fake"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"
	dnsfake "github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns/fake"

	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	subscription  = "00000000-0000-0000-0000-000000000001"
	resourceGroup = "dns"
	groupID       = "/subscriptions/" + subscription + "/resourceGroups/" + resourceGroup
)

// cloud is the part of Azure the driver calls, behind the Azure SDK's fake servers.
type cloud struct {
	mu          sync.Mutex
	zones       map[string]map[string]*armdns.RecordSet
	assignments []*armauthorization.RoleAssignment
	writes      int
	// refuse fails every call with an HTTP status and one of Azure's error codes.
	refuse struct {
		status int
		code   string
	}
	// duplicates accepts a second role assignment like one it holds, which Azure refuses.
	duplicates bool
	// latency is how long each call takes.
	latency time.Duration
	// beforeWrite runs once, between the driver's reads and its first write.
	beforeWrite func()
}

func newCloud(zones ...string) *cloud {
	c := &cloud{zones: map[string]map[string]*armdns.RecordSet{}}
	for _, zone := range zones {
		c.addZone(zone)
	}
	return c
}

func (c *cloud) addZone(zone string) {
	c.zones[zone] = map[string]*armdns.RecordSet{}
	c.put(zone, "@", "SOA", &armdns.RecordSetProperties{TTL: to.Ptr[int64](3600), SoaRecord: &armdns.SoaRecord{Host: to.Ptr("ns1-01.azure-dns.com.")}})
	c.put(zone, "@", "NS", &armdns.RecordSetProperties{TTL: to.Ptr[int64](172800), NsRecords: []*armdns.NsRecord{{Nsdname: to.Ptr("ns1-01.azure-dns.com.")}}})
}

func (c *cloud) put(zone, name, kind string, properties *armdns.RecordSetProperties) *armdns.RecordSet {
	c.writes++
	set := &armdns.RecordSet{
		Name: &name, Type: to.Ptr("Microsoft.Network/dnszones/" + kind),
		Etag: to.Ptr("etag-" + strconv.Itoa(c.writes)), Properties: properties,
	}
	c.zones[zone][name+"/"+kind] = set
	return set
}

func (c *cloud) describe(zone string) armdns.Zone {
	return armdns.Zone{
		ID: to.Ptr(groupID + "/providers/Microsoft.Network/dnszones/" + zone), Name: &zone,
		Properties: &armdns.ZoneProperties{NameServers: []*string{to.Ptr("ns1-01.azure-dns.com."), to.Ptr("ns2-01.azure-dns.net.")}},
	}
}

// assign makes a role assignment as anyone but the driver would.
func (c *cloud) assign(scope, principal, role string) {
	id := scope + "/providers/Microsoft.Authorization/roleAssignments/made-elsewhere-" + strconv.Itoa(len(c.assignments))
	c.assignments = append(c.assignments, &armauthorization.RoleAssignment{ID: &id, Name: to.Ptr("made-elsewhere"), Properties: &armauthorization.RoleAssignmentProperties{
		Scope: &scope, PrincipalID: &principal, RoleDefinitionID: to.Ptr("/subscriptions/" + subscription + "/providers/Microsoft.Authorization/roleDefinitions/" + role),
	}})
}

// precondition is the status of a conditional write, or 0 when it may go on.
func precondition(existing *armdns.RecordSet, ifMatch, ifNoneMatch *string) int {
	if value(ifNoneMatch) == "*" && existing != nil || ifMatch != nil && (existing == nil || *existing.Etag != *ifMatch) {
		return http.StatusPreconditionFailed
	}
	return 0
}

// enter locks the cloud for one call, and says with which error the call fails, if any.
func (c *cloud) enter(zone string, writes bool) (status int, code string, leave func()) {
	c.mu.Lock()
	if hook := c.beforeWrite; writes && hook != nil {
		c.beforeWrite = nil
		hook()
	}
	if c.refuse.status != 0 {
		return c.refuse.status, c.refuse.code, c.mu.Unlock
	}
	if _, ok := c.zones[zone]; !ok && zone != "" {
		return http.StatusNotFound, "ParentResourceNotFound", c.mu.Unlock
	}
	return 0, "", c.mu.Unlock
}

func (c *cloud) zonesServer() dnsfake.ZonesServer {
	return dnsfake.ZonesServer{
		Get: func(_ context.Context, _, zone string, _ *armdns.ZonesClientGetOptions) (response azfake.Responder[armdns.ZonesClientGetResponse], failure azfake.ErrorResponder) {
			status, code, leave := c.enter("", false)
			defer leave()
			if _, ok := c.zones[zone]; !ok && status == 0 {
				status, code = http.StatusNotFound, "ResourceNotFound"
			}
			if status != 0 {
				failure.SetResponseError(status, code)
				return
			}
			response.SetResponse(http.StatusOK, armdns.ZonesClientGetResponse{Zone: c.describe(zone)}, nil)
			return
		},
		CreateOrUpdate: func(_ context.Context, _, zone string, given armdns.Zone, options *armdns.ZonesClientCreateOrUpdateOptions) (response azfake.Responder[armdns.ZonesClientCreateOrUpdateResponse], failure azfake.ErrorResponder) {
			status, code, leave := c.enter("", true)
			defer leave()
			if _, exists := c.zones[zone]; exists && options != nil && value(options.IfNoneMatch) == "*" && status == 0 {
				status, code = http.StatusPreconditionFailed, "PreconditionFailed"
			}
			if value(given.Location) != "global" && status == 0 {
				status, code = http.StatusBadRequest, "LocationRequired"
			}
			if status != 0 {
				failure.SetResponseError(status, code)
				return
			}
			c.addZone(zone)
			response.SetResponse(http.StatusCreated, armdns.ZonesClientCreateOrUpdateResponse{Zone: c.describe(zone)}, nil)
			return
		},
		NewListByResourceGroupPager: func(string, *armdns.ZonesClientListByResourceGroupOptions) (response azfake.PagerResponder[armdns.ZonesClientListByResourceGroupResponse]) {
			c.mu.Lock()
			defer c.mu.Unlock()
			response.AddPage(http.StatusOK, armdns.ZonesClientListByResourceGroupResponse{}, nil)
			for zone := range c.zones {
				response.AddPage(http.StatusOK, armdns.ZonesClientListByResourceGroupResponse{
					ZoneListResult: armdns.ZoneListResult{Value: []*armdns.Zone{to.Ptr(c.describe(zone))}},
				}, nil)
			}
			return
		},
		BeginDelete: func(_ context.Context, _, zone string, _ *armdns.ZonesClientBeginDeleteOptions) (response azfake.PollerResponder[armdns.ZonesClientDeleteResponse], failure azfake.ErrorResponder) {
			status, code, leave := c.enter("", true)
			defer leave()
			if status != 0 {
				failure.SetResponseError(status, code)
				return
			}
			if _, exists := c.zones[zone]; !exists {
				response.SetTerminalResponse(http.StatusNoContent, armdns.ZonesClientDeleteResponse{}, nil)
				return
			}
			delete(c.zones, zone)
			response.SetTerminalResponse(http.StatusOK, armdns.ZonesClientDeleteResponse{}, nil)
			return
		},
	}
}

func (c *cloud) recordsServer() dnsfake.RecordSetsServer {
	return dnsfake.RecordSetsServer{
		Get: func(_ context.Context, _, zone, name string, kind armdns.RecordType, _ *armdns.RecordSetsClientGetOptions) (response azfake.Responder[armdns.RecordSetsClientGetResponse], failure azfake.ErrorResponder) {
			status, code, leave := c.enter(zone, false)
			defer leave()
			set := c.zones[zone][name+"/"+string(kind)]
			if set == nil && status == 0 {
				status, code = http.StatusNotFound, "NotFound"
			}
			if status != 0 {
				failure.SetResponseError(status, code)
				return
			}
			response.SetResponse(http.StatusOK, armdns.RecordSetsClientGetResponse{RecordSet: *set}, nil)
			return
		},
		CreateOrUpdate: func(_ context.Context, _, zone, name string, kind armdns.RecordType, given armdns.RecordSet, options *armdns.RecordSetsClientCreateOrUpdateOptions) (response azfake.Responder[armdns.RecordSetsClientCreateOrUpdateResponse], failure azfake.ErrorResponder) {
			status, code, leave := c.enter(zone, true)
			defer leave()
			if status == 0 {
				status, code = precondition(c.zones[zone][name+"/"+string(kind)], options.IfMatch, options.IfNoneMatch), "PreconditionFailed"
			}
			for key := range c.zones[zone] {
				sibling, siblingKind, _ := strings.Cut(key, "/")
				if status == 0 && sibling == name && siblingKind != string(kind) && (siblingKind == "CNAME" || kind == armdns.RecordTypeCNAME) {
					status, code = http.StatusConflict, "Conflict"
				}
			}
			if status != 0 {
				failure.SetResponseError(status, code)
				return
			}
			set := c.put(zone, name, string(kind), given.Properties)
			response.SetResponse(http.StatusCreated, armdns.RecordSetsClientCreateOrUpdateResponse{RecordSet: *set}, nil)
			return
		},
		Delete: func(_ context.Context, _, zone, name string, kind armdns.RecordType, options *armdns.RecordSetsClientDeleteOptions) (response azfake.Responder[armdns.RecordSetsClientDeleteResponse], failure azfake.ErrorResponder) {
			status, code, leave := c.enter(zone, true)
			defer leave()
			if status == 0 && options != nil {
				status, code = precondition(c.zones[zone][name+"/"+string(kind)], options.IfMatch, nil), "PreconditionFailed"
			}
			if status != 0 {
				failure.SetResponseError(status, code)
				return
			}
			delete(c.zones[zone], name+"/"+string(kind))
			response.SetResponse(http.StatusOK, armdns.RecordSetsClientDeleteResponse{}, nil)
			return
		},
		// One set to a page, so a list that stops at the first page shows.
		NewListAllByDNSZonePager: func(_, zone string, _ *armdns.RecordSetsClientListAllByDNSZoneOptions) (response azfake.PagerResponder[armdns.RecordSetsClientListAllByDNSZoneResponse]) {
			status, code, leave := c.enter(zone, false)
			defer leave()
			if status != 0 {
				response.AddResponseError(status, code)
				return
			}
			for _, key := range slices.Sorted(maps.Keys(c.zones[zone])) {
				response.AddPage(http.StatusOK, armdns.RecordSetsClientListAllByDNSZoneResponse{
					RecordSetListResult: armdns.RecordSetListResult{Value: []*armdns.RecordSet{c.zones[zone][key]}},
				}, nil)
			}
			return
		},
	}
}

func (c *cloud) rolesServer() rolesfake.RoleAssignmentsServer {
	return rolesfake.RoleAssignmentsServer{
		// Gives the assignments on what holds the scope too.
		NewListForScopePager: func(scope string, _ *armauthorization.RoleAssignmentsClientListForScopeOptions) (response azfake.PagerResponder[armauthorization.RoleAssignmentsClientListForScopeResponse]) {
			c.mu.Lock()
			defer c.mu.Unlock()
			response.AddPage(http.StatusOK, armauthorization.RoleAssignmentsClientListForScopeResponse{}, nil)
			for _, assignment := range c.assignments {
				if strings.HasPrefix(strings.ToLower("/"+scope), strings.ToLower(*assignment.Properties.Scope)) {
					response.AddPage(http.StatusOK, armauthorization.RoleAssignmentsClientListForScopeResponse{
						RoleAssignmentListResult: armauthorization.RoleAssignmentListResult{Value: []*armauthorization.RoleAssignment{assignment}},
					}, nil)
				}
			}
			return
		},
		Create: func(_ context.Context, scope, name string, given armauthorization.RoleAssignmentCreateParameters, _ *armauthorization.RoleAssignmentsClientCreateOptions) (response azfake.Responder[armauthorization.RoleAssignmentsClientCreateResponse], failure azfake.ErrorResponder) {
			status, code, leave := c.enter("", true)
			defer leave()
			made := *given.Properties
			made.Scope = to.Ptr("/" + scope)
			for _, held := range c.assignments {
				p := held.Properties
				if status == 0 && !c.duplicates && strings.EqualFold(*p.Scope, *made.Scope) && *p.PrincipalID == *made.PrincipalID && strings.EqualFold(*p.RoleDefinitionID, *made.RoleDefinitionID) {
					status, code = http.StatusConflict, "RoleAssignmentExists"
				}
			}
			if status != 0 {
				failure.SetResponseError(status, code)
				return
			}
			assignment := &armauthorization.RoleAssignment{ID: to.Ptr("/" + scope + "/providers/Microsoft.Authorization/roleAssignments/" + name), Name: &name, Properties: &made}
			c.assignments = append(c.assignments, assignment)
			response.SetResponse(http.StatusCreated, armauthorization.RoleAssignmentsClientCreateResponse{RoleAssignment: *assignment}, nil)
			return
		},
		DeleteByID: func(_ context.Context, id string, _ *armauthorization.RoleAssignmentsClientDeleteByIDOptions) (response azfake.Responder[armauthorization.RoleAssignmentsClientDeleteByIDResponse], _ azfake.ErrorResponder) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.assignments = slices.DeleteFunc(c.assignments, func(a *armauthorization.RoleAssignment) bool { return *a.ID == "/"+id })
			response.SetResponse(http.StatusOK, armauthorization.RoleAssignmentsClientDeleteByIDResponse{}, nil)
			return
		},
	}
}

// entra answers a login as Microsoft Entra ID does, and lets it in unless it has a refusal.
type entra struct {
	refusal *http.Response
	// assertions records the federated token of each login.
	assertions *[]string
}

func (e entra) Do(request *http.Request) (*http.Response, error) {
	const tenant = "https://login.microsoftonline.com/33333333-3333-3333-3333-333333333333"
	switch {
	case strings.HasSuffix(request.URL.Path, "/openid-configuration"):
		return reply(http.StatusOK, `{"token_endpoint": "`+tenant+`/token", "authorization_endpoint": "`+tenant+`/authorize", "issuer": "`+tenant+`"}`), nil
	case strings.HasSuffix(request.URL.Path, "/discovery/instance"):
		return reply(http.StatusOK, `{"tenant_discovery_endpoint": "`+tenant+`/openid-configuration", "metadata": []}`), nil
	case e.refusal != nil:
		return e.refusal, nil
	case e.assertions != nil:
		if err := request.ParseForm(); err != nil {
			return nil, err
		}
		*e.assertions = append(*e.assertions, request.PostForm.Get("client_assertion"))
	}
	// A JWT whose one claim is the service principal's object id.
	token := "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"oid": "`+principal+`"}`)) + ".e30"
	return reply(http.StatusOK, `{"token_type": "Bearer", "expires_in": 3600, "access_token": "`+token+`"}`), nil
}

func reply(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status),
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)),
	}
}

// transport sends each call to the server that answers it.
type transport struct {
	login, dns, roles policy.Transporter
	latency           time.Duration
}

func (t transport) Do(request *http.Request) (*http.Response, error) {
	time.Sleep(t.latency)
	if request.URL.Host != "management.azure.com" {
		response, err := t.login.Do(request)
		response.Request = request
		return response, err
	}
	if api, _ := request.Context().Value(runtime.CtxAPINameKey{}).(string); strings.HasPrefix(api, "RoleAssignmentsClient.") {
		return t.roles.Do(request)
	}
	return t.dns.Do(request)
}

// busy lets a number of lists through each minute, as Azure does for each zone, and refuses the rest until the next.
type busy struct {
	policy.Transporter
	lists, seen int
	since       time.Time
}

func (b *busy) Do(request *http.Request) (*http.Response, error) {
	if api, _ := request.Context().Value(runtime.CtxAPINameKey{}).(string); api != "RecordSetsClient.NewListAllByDNSZonePager" {
		return b.Transporter.Do(request)
	}
	if time.Since(b.since) >= time.Minute {
		b.since, b.seen = time.Now(), 0
	}
	if b.seen++; b.seen <= b.lists {
		return b.Transporter.Do(request)
	}
	response := reply(http.StatusTooManyRequests, `{"code": "Throttled", "message": "Too many requests."}`)
	response.Header.Set("Retry-After", strconv.Itoa(int(math.Ceil(time.Until(b.since.Add(time.Minute)).Seconds()))))
	response.Request = request
	return response, nil
}

// throttledOnce refuses the first list of a zone's records, and asks for a wait of 59 seconds.
type throttledOnce struct {
	policy.Transporter
	refused bool
}

func (o *throttledOnce) Do(request *http.Request) (*http.Response, error) {
	if api, _ := request.Context().Value(runtime.CtxAPINameKey{}).(string); o.refused || api != "RecordSetsClient.NewListAllByDNSZonePager" {
		return o.Transporter.Do(request)
	}
	o.refused = true
	response := reply(http.StatusTooManyRequests, `{"code": "Throttled", "message": "Too many requests."}`)
	response.Header.Set("Retry-After", "59")
	response.Request = request
	return response, nil
}

// driver is the Azure driver on this cloud.
func (c *cloud) driver() sdk.Driver { return driver("test", c.transport()) }

func (c *cloud) transport() policy.Transporter {
	return transport{
		login: entra{}, latency: c.latency,
		dns: dnsfake.NewServerFactoryTransport(&dnsfake.ServerFactory{
			RecordSetsServer: c.recordsServer(), ZonesServer: c.zonesServer(),
		}),
		roles: rolesfake.NewServerFactoryTransport(&rolesfake.ServerFactory{RoleAssignmentsServer: c.rolesServer()}),
	}
}
