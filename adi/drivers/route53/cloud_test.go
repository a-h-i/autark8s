// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/adi/sdk"
)

const accountID = "123456789012"

// cloud is the part of AWS the driver calls, at the level of HTTP: Route 53, IAM and STS.
type cloud struct {
	mu    sync.Mutex
	zones []*fakeZone
	// references are those of every zone made, deleted ones included.
	references map[string]bool
	// users are the IAM users' inline policies, by ARN and policy name.
	users map[string]map[string]string
	// keys are the users' access keys. A call signed with one may do what its user's policies allow.
	keys map[string]string
	made int
	// page is the most sets, zones or users in one answer, under what AWS allows.
	page int
	// refuse answers every call with an error.
	refuse *awsError
	// latency is how long each call takes.
	latency time.Duration
	// beforeChange runs once, before a batch or a new zone.
	beforeChange func()
	// beforeDelete runs before a zone's deletion.
	beforeDelete func()
	// beforeQuery runs before each call of IAM.
	beforeQuery        func(action string)
	denyAccountDetails bool
	// loseAnswers is how many batches are made and then answered with an HTTP 500.
	loseAnswers int
	// calls counts the calls by operation.
	calls map[string]int
	// tokens records the web identity token of each login.
	tokens []string
}

type fakeZone struct {
	id, name  string
	reference string
	private   bool
	sets      []xmlSet
}

type awsError struct {
	status        int
	code, message string
}

func (e *awsError) Error() string { return e.code }

type xmlSet struct {
	Name          string
	Type          string
	SetIdentifier string    `xml:",omitempty"`
	Weight        *int      `xml:",omitempty"`
	TTL           *int      `xml:",omitempty"`
	Values        xmlValues `xml:"ResourceRecords"`
	AliasTarget   *xmlAlias `xml:",omitempty"`
}

// xmlValues are a set's values, each in a ResourceRecord of its own. An alias has none, and no ResourceRecords.
type xmlValues []string

type xmlRecords struct {
	Records []struct{ Value string } `xml:"ResourceRecord"`
}

func (v xmlValues) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	if len(v) == 0 {
		return nil
	}
	var records xmlRecords
	for _, value := range v {
		records.Records = append(records.Records, struct{ Value string }{value})
	}
	return e.EncodeElement(records, start)
}

func (v *xmlValues) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var records xmlRecords
	err := d.DecodeElement(&records, &start)
	for _, record := range records.Records {
		*v = append(*v, record.Value)
	}
	return err
}

type xmlAlias struct {
	HostedZoneId, DNSName string
	EvaluateTargetHealth  bool
}

func newCloud(zones ...string) *cloud {
	c := &cloud{references: map[string]bool{}, users: map[string]map[string]string{}, keys: map[string]string{}, calls: map[string]int{}, page: 1000}
	for _, zone := range zones {
		c.addZone(zone)
	}
	return c
}

func seconds(ttl int) *int { return &ttl }

func (c *cloud) addZone(name string) *fakeZone {
	c.made++
	zone := &fakeZone{id: fmt.Sprintf("Z%020d", c.made), name: name + ".", reference: "by-hand"}
	zone.sets = []xmlSet{
		{Name: zone.name, Type: "NS", TTL: seconds(172800), Values: []string{"ns-1.awsdns-01.com.", "ns-2.awsdns-02.net.", "ns-3.awsdns-03.org.", "ns-4.awsdns-04.co.uk."}},
		{Name: zone.name, Type: "SOA", TTL: seconds(900), Values: []string{"ns-1.awsdns-01.com. awsdns-hostmaster.amazon.com. 1 7200 900 1209600 86400"}},
	}
	c.zones = append(c.zones, zone)
	return zone
}

func (c *cloud) addUser(arn string) { c.users[arn] = map[string]string{} }

func (c *cloud) zone(name string) *fakeZone {
	for _, zone := range c.zones {
		if zone.name == name+"." {
			return zone
		}
	}
	return nil
}

// put stores a set as anyone but the driver would.
func (z *fakeZone) put(set xmlSet) {
	z.sets = slices.DeleteFunc(z.sets, set.sameKey)
	z.sets = append(z.sets, set)
	slices.SortFunc(z.sets, func(a, b xmlSet) int { return strings.Compare(a.order(), b.order()) })
}

func (z *fakeZone) get(name, kind string) *xmlSet {
	for i := range z.sets {
		if z.sets[i].Name == name+"." && z.sets[i].Type == kind {
			return &z.sets[i]
		}
	}
	return nil
}

func (s xmlSet) sameKey(other xmlSet) bool {
	return s.Name == other.Name && s.Type == other.Type && s.SetIdentifier == other.SetIdentifier
}

// order sorts by the name with its labels reversed, then by type.
func (s xmlSet) order() string { return reversed(s.Name) + " " + s.Type + " " + s.SetIdentifier }

func reversed(name string) string {
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	slices.Reverse(labels)
	return strings.Join(labels, ".") + "."
}

// storedName is a name as Route 53 keeps it: in lower case, with a trailing dot and the star escaped.
func storedName(name string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSuffix(name, ".")), "*", `\052`) + "."
}

func (c *cloud) driver() sdk.Driver { return driver("test", c) }

// Do answers one call.
func (c *cloud) Do(request *http.Request) (*http.Response, error) {
	time.Sleep(c.latency)
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	var body []byte
	if request.Body != nil {
		body, _ = io.ReadAll(request.Body)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var answer any
	var err error
	if c.refuse != nil {
		err = c.refuse
	} else if denied := c.authorize(request); denied != nil {
		err = denied
	} else if service, _, _ := strings.Cut(request.URL.Host, "."); service == "route53" {
		answer, err = c.route53(request.Method, strings.Trim(strings.TrimPrefix(request.URL.Path, "/2013-04-01/"), "/"), request.URL.Query(), body)
	} else {
		form, _ := url.ParseQuery(string(body))
		answer, err = c.query(form)
	}
	if err != nil {
		return refusal(request, err.(*awsError)), nil
	}
	text, err := xml.Marshal(answer)
	if err != nil {
		return nil, err
	}
	return respond(request, http.StatusOK, string(text)), nil
}

var signedWith = regexp.MustCompile(`Credential=([^/]+)/`)

// authorize refuses what the policies of an access key's user do not allow.
func (c *cloud) authorize(request *http.Request) error {
	signed := signedWith.FindStringSubmatch(request.Header.Get("Authorization"))
	if signed == nil {
		return nil
	}
	user, limited := c.keys[signed[1]]
	if !limited {
		return nil
	}
	resource := strings.Trim(strings.TrimPrefix(request.URL.Path, "/2013-04-01/"), "/")
	zone, isSets := strings.CutSuffix(resource, "/rrset")
	action := map[string]string{
		"GET hostedzonesbyname": "ListHostedZonesByName", "POST hostedzone": "CreateHostedZone",
	}[request.Method+" "+resource]
	if isSets {
		action = map[string]string{http.MethodGet: "ListResourceRecordSets", http.MethodPost: "ChangeResourceRecordSets"}[request.Method]
	}
	for _, document := range c.users[user] {
		var held policy
		_ = json.Unmarshal([]byte(document), &held)
		for _, allowed := range held.Statement {
			if slices.Contains(allowed.Action, "route53:"+action) && (allowed.Resource == "*" || allowed.Resource == "arn:aws:route53:::"+zone) {
				return nil
			}
		}
	}
	return &awsError{http.StatusForbidden, "AccessDenied", "User: " + user + " is not authorized to perform: route53:" + action}
}

func respond(request *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/xml"}}, Body: io.NopCloser(strings.NewReader(body)), Request: request}
}

// refusal writes an error as AWS does. Route 53 has a form of its own for a batch's.
func refusal(request *http.Request, e *awsError) *http.Response {
	var message strings.Builder
	_ = xml.EscapeText(&message, []byte(e.message))
	if e.code == "InvalidChangeBatch" {
		return respond(request, e.status, `<InvalidChangeBatch xmlns="https://route53.amazonaws.com/doc/2013-04-01/"><Messages><Message>`+message.String()+`</Message></Messages></InvalidChangeBatch>`)
	}
	return respond(request, e.status, `<ErrorResponse><Error><Type>Sender</Type><Code>`+e.code+`</Code><Message>`+message.String()+`</Message></Error></ErrorResponse>`)
}

type xmlZone struct {
	Id, Name, CallerReference string
	Config                    struct{ PrivateZone bool }
	ResourceRecordSetCount    int
}

func (z *fakeZone) describe() xmlZone {
	described := xmlZone{Id: "/hostedzone/" + z.id, Name: z.name, CallerReference: z.reference, ResourceRecordSetCount: len(z.sets)}
	described.Config.PrivateZone = z.private
	return described
}

type xmlDelegation struct {
	NameServers []string `xml:"NameServers>NameServer"`
}

func (z *fakeZone) delegation() xmlDelegation { return xmlDelegation{z.sets[0].Values} }

func (c *cloud) route53(method, resource string, query url.Values, body []byte) (any, error) {
	parts := strings.Split(resource, "/")
	switch {
	case method == http.MethodGet && resource == "hostedzonesbyname":
		return c.listZones(query)
	case method == http.MethodPost && resource == "hostedzone":
		return c.createZone(body)
	}
	if len(parts) < 2 || parts[0] != "hostedzone" {
		return nil, &awsError{http.StatusNotFound, "UnknownOperationException", resource}
	}
	i := slices.IndexFunc(c.zones, func(z *fakeZone) bool { return z.id == parts[1] })
	if i < 0 {
		return nil, &awsError{http.StatusNotFound, "NoSuchHostedZone", "No hosted zone found with ID: " + parts[1]}
	}
	zone := c.zones[i]
	switch operation := method + " " + path.Join(parts[2:]...); operation {
	case "GET ":
		c.calls["GetHostedZone"]++
		return struct {
			XMLName       xml.Name `xml:"GetHostedZoneResponse"`
			HostedZone    xmlZone
			DelegationSet xmlDelegation
		}{HostedZone: zone.describe(), DelegationSet: zone.delegation()}, nil
	case "DELETE ":
		c.calls["DeleteHostedZone"]++
		if c.beforeDelete != nil {
			c.beforeDelete()
		}
		if len(zone.sets) > 2 {
			return nil, &awsError{http.StatusBadRequest, "HostedZoneNotEmpty", "The specified hosted zone contains non-required resource record sets and so cannot be deleted."}
		}
		c.zones = slices.Delete(c.zones, i, i+1)
		return struct {
			XMLName xml.Name `xml:"DeleteHostedZoneResponse"`
		}{}, nil
	case "GET rrset":
		return c.listSets(zone, query)
	case "POST rrset":
		return c.change(zone, body)
	default:
		return nil, &awsError{http.StatusNotFound, "UnknownOperationException", operation}
	}
}

// limit is how many items an answer holds.
func (c *cloud) limit(query url.Values, parameter string, most int) int {
	if asked, err := strconv.Atoi(query.Get(parameter)); err == nil {
		most = min(most, asked)
	}
	return min(most, c.page)
}

func (c *cloud) listZones(query url.Values) (any, error) {
	c.calls["ListHostedZonesByName"]++
	type response struct {
		XMLName                       xml.Name  `xml:"ListHostedZonesByNameResponse"`
		HostedZones                   []xmlZone `xml:"HostedZones>HostedZone"`
		IsTruncated                   bool
		NextDNSName, NextHostedZoneId string `xml:",omitempty"`
		MaxItems                      int
	}
	sorted := slices.SortedFunc(slices.Values(c.zones), func(a, b *fakeZone) int {
		return strings.Compare(reversed(a.name)+" "+a.id, reversed(b.name)+" "+b.id)
	})
	listed, limit := response{}, c.limit(query, "maxitems", 100)
	for _, zone := range sorted {
		if from := query.Get("dnsname"); from != "" && reversed(zone.name)+" "+zone.id < reversed(storedName(from))+" "+query.Get("hostedzoneid") {
			continue
		}
		if len(listed.HostedZones) == limit {
			listed.IsTruncated, listed.NextDNSName, listed.NextHostedZoneId = true, zone.name, zone.id
			break
		}
		listed.HostedZones = append(listed.HostedZones, zone.describe())
	}
	return listed, nil
}

func (c *cloud) hook() {
	if hook := c.beforeChange; hook != nil {
		c.beforeChange = nil
		hook()
	}
}

func (c *cloud) createZone(body []byte) (any, error) {
	c.calls["CreateHostedZone"]++
	c.hook()
	var request struct{ Name, CallerReference string }
	if err := xml.Unmarshal(body, &request); err != nil || request.CallerReference == "" || len(request.CallerReference) > 128 {
		return nil, &awsError{http.StatusBadRequest, "InvalidInput", "Invalid request"}
	}
	if c.references[request.CallerReference] {
		return nil, &awsError{http.StatusConflict, "HostedZoneAlreadyExists", "A hosted zone has already been created with the specified caller reference."}
	}
	c.references[request.CallerReference] = true
	zone := c.addZone(request.Name)
	zone.reference = request.CallerReference
	return struct {
		XMLName       xml.Name `xml:"CreateHostedZoneResponse"`
		HostedZone    xmlZone
		DelegationSet xmlDelegation
	}{HostedZone: zone.describe(), DelegationSet: zone.delegation()}, nil
}

func (c *cloud) listSets(zone *fakeZone, query url.Values) (any, error) {
	c.calls["ListResourceRecordSets"]++
	type response struct {
		XMLName                                              xml.Name `xml:"ListResourceRecordSetsResponse"`
		ResourceRecordSets                                   []xmlSet `xml:"ResourceRecordSets>ResourceRecordSet"`
		IsTruncated                                          bool
		NextRecordName, NextRecordType, NextRecordIdentifier string `xml:",omitempty"`
		MaxItems                                             int
	}
	from, listed, limit := "", response{}, c.limit(query, "maxitems", pageSize)
	if name := query.Get("name"); name != "" {
		from = xmlSet{Name: storedName(name), Type: query.Get("type"), SetIdentifier: query.Get("identifier")}.order()
	}
	for _, set := range zone.sets {
		if set.order() < from {
			continue
		}
		if len(listed.ResourceRecordSets) == limit {
			listed.IsTruncated, listed.NextRecordName, listed.NextRecordType, listed.NextRecordIdentifier = true, set.Name, set.Type, set.SetIdentifier
			break
		}
		listed.ResourceRecordSets = append(listed.ResourceRecordSets, set)
	}
	return listed, nil
}

// txtValue is one or more quoted strings of at most 255 bytes, an escape counting as one.
var txtValue = regexp.MustCompile(`^"(\\[0-7]{3}|\\["\\]|[ !#-\[\]-~]){0,255}"( "(\\[0-7]{3}|\\["\\]|[ !#-\[\]-~]){0,255}")*$`)

// change makes a batch as a whole or not at all.
func (c *cloud) change(zone *fakeZone, body []byte) (any, error) {
	c.calls["ChangeResourceRecordSets"]++
	c.hook()
	var request struct {
		Changes []struct {
			Action string
			Set    xmlSet `xml:"ResourceRecordSet"`
		} `xml:"ChangeBatch>Changes>Change"`
	}
	if err := xml.Unmarshal(body, &request); err != nil || len(request.Changes) == 0 {
		return nil, &awsError{http.StatusBadRequest, "InvalidInput", "Invalid XML"}
	}
	refuse := func(format string, args ...any) (any, error) {
		return nil, &awsError{http.StatusBadRequest, "InvalidChangeBatch", fmt.Sprintf(format, args...)}
	}
	after, records, characters := &fakeZone{sets: slices.Clone(zone.sets)}, 0, 0
	for _, change := range request.Changes {
		set := change.Set
		set.Name = storedName(set.Name)
		records += max(1, len(set.Values))
		existing := slices.IndexFunc(after.sets, set.sameKey)
		for _, value := range set.Values {
			characters += len(value)
			if len(value) > 4000 {
				return nil, &awsError{http.StatusBadRequest, "InvalidInput", "Invalid XML ; cvc-maxLength-valid: Value '" + value + "' is not facet-valid with respect to maxLength '4000' for type 'RData'."}
			}
			if set.Type == "TXT" && !txtValue.MatchString(value) {
				return refuse("Invalid Resource Record: FATAL problem: InvalidCharacterString or CharacterStringTooLong encountered with '%.20s'", value)
			}
		}
		switch change.Action {
		case "DELETE":
			if existing < 0 {
				return refuse("Tried to delete resource record set [name='%s', type='%s'] but it was not found", set.Name, set.Type)
			}
			if held := after.sets[existing]; !sameSet(held, set) {
				return refuse("Tried to delete resource record set [name='%s', type='%s'] but the values provided do not match the current values", set.Name, set.Type)
			}
			after.sets = slices.Delete(after.sets, existing, existing+1)
		case "CREATE":
			if existing >= 0 {
				return refuse("Tried to create resource record set [name='%s', type='%s'] but it already exists", set.Name, set.Type)
			}
			beside := slices.IndexFunc(after.sets, func(held xmlSet) bool {
				return held.Name == set.Name && (held.Type == "CNAME") != (set.Type == "CNAME")
			})
			if beside >= 0 && set.Type == "CNAME" {
				return refuse("RRSet of type CNAME with DNS name %s is not permitted as it conflicts with other records with the same DNS name in zone %s", set.Name, zone.name)
			}
			if beside >= 0 {
				return refuse("RRSet of type %s with DNS name %s is not permitted because a conflicting RRSet of type CNAME with the same DNS name already exists in zone %s", set.Type, set.Name, zone.name)
			}
			after.put(set)
		default:
			return nil, &awsError{http.StatusBadRequest, "InvalidInput", change.Action}
		}
	}
	for _, kind := range []string{"NS", "SOA"} {
		if after.get(strings.TrimSuffix(zone.name, "."), kind) == nil {
			return refuse("A HostedZone must contain at least one %s record for the zone itself.", kind)
		}
	}
	if records > maxRecords || characters > maxCharacters {
		return refuse("Number of records or characters limit exceeded")
	}
	zone.sets = after.sets
	if c.loseAnswers > 0 {
		c.loseAnswers--
		return nil, &awsError{http.StatusInternalServerError, "InternalFailure", "lost"}
	}
	return struct {
		XMLName    xml.Name `xml:"ChangeResourceRecordSetsResponse"`
		ChangeInfo struct{ Id, Status, SubmittedAt string }
	}{ChangeInfo: struct{ Id, Status, SubmittedAt string }{"/change/C1", "PENDING", "2026-01-01T00:00:00Z"}}, nil
}

func sameSet(a, b xmlSet) bool {
	ttl := func(s xmlSet) int {
		if s.TTL == nil {
			return 0
		}
		return *s.TTL
	}
	alias := func(s xmlSet) xmlAlias {
		if s.AliasTarget == nil {
			return xmlAlias{}
		}
		return *s.AliasTarget
	}
	return ttl(a) == ttl(b) && alias(a) == alias(b) && slices.Equal(slices.Sorted(slices.Values([]string(a.Values))), slices.Sorted(slices.Values([]string(b.Values))))
}

// query answers IAM and STS.
func (c *cloud) query(form url.Values) (any, error) {
	action := form.Get("Action")
	c.calls[action]++
	if c.beforeQuery != nil {
		c.beforeQuery(action)
	}
	if action == "AssumeRoleWithWebIdentity" {
		c.tokens = append(c.tokens, form.Get("WebIdentityToken"))
		return inner("AssumeRoleWithWebIdentityResponse", "AssumeRoleWithWebIdentityResult",
			`<Credentials><AccessKeyId>ASIATAKEN</AccessKeyId><SecretAccessKey>taken</SecretAccessKey><SessionToken>session</SessionToken><Expiration>`+
				time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`</Expiration></Credentials>`), nil
	}
	if action == "GetAccountAuthorizationDetails" {
		if c.denyAccountDetails {
			return nil, &awsError{http.StatusForbidden, "AccessDenied", "account details denied"}
		}
		if form.Get("Filter.member.1") != "User" {
			return nil, &awsError{http.StatusBadRequest, "InvalidInput", "expected a user filter"}
		}
		return c.pageOf(form, action, "UserDetailList", slices.Sorted(maps.Keys(c.users)), func(arn string) string {
			var policies strings.Builder
			for name, document := range c.users[arn] {
				policies.WriteString("<member><PolicyName>" + name + "</PolicyName><PolicyDocument>" + url.PathEscape(document) + "</PolicyDocument></member>")
			}
			return describeUser(arn) + "<UserPolicyList>" + policies.String() + "</UserPolicyList>"
		}), nil
	}
	if action == "ListUsers" {
		arns := slices.Sorted(maps.Keys(c.users))
		return c.pageOf(form, action, "Users", arns, describeUser), nil
	}
	if action == "CreateUser" {
		arn := "arn:aws:iam::" + accountID + ":user" + form.Get("Path") + form.Get("UserName")
		c.addUser(arn)
		return inner("CreateUserResponse", "CreateUserResult", "<User>"+describeUser(arn)+"</User>"), nil
	}
	var user string
	for arn := range c.users {
		if path.Base(arn) == form.Get("UserName") {
			user = arn
		}
	}
	missing := func(what string) error {
		return &awsError{http.StatusNotFound, "NoSuchEntity", what + " cannot be found."}
	}
	if user == "" {
		return nil, missing("The user with name " + form.Get("UserName"))
	}
	policies, name := c.users[user], form.Get("PolicyName")
	document, held := policies[name]
	switch action {
	case "DeleteUser":
		if len(policies) > 0 || slices.Contains(slices.Collect(maps.Values(c.keys)), user) {
			return nil, &awsError{http.StatusConflict, "DeleteConflict", "Cannot delete entity, must delete policies first."}
		}
		delete(c.users, user)
	case "CreateAccessKey":
		c.made++
		id := fmt.Sprintf("AKIAMADE%d", c.made)
		c.keys[id] = user
		return inner("CreateAccessKeyResponse", "CreateAccessKeyResult", "<AccessKey><UserName>x</UserName><AccessKeyId>"+id+"</AccessKeyId><Status>Active</Status><SecretAccessKey>made</SecretAccessKey></AccessKey>"), nil
	case "ListAccessKeys":
		ids := slices.DeleteFunc(slices.Sorted(maps.Keys(c.keys)), func(id string) bool { return c.keys[id] != user })
		return c.pageOf(form, action, "AccessKeyMetadata", ids, func(id string) string { return "<AccessKeyId>" + id + "</AccessKeyId>" }), nil
	case "DeleteAccessKey":
		delete(c.keys, form.Get("AccessKeyId"))
	case "GetUser":
		return inner("GetUserResponse", "GetUserResult", "<User>"+describeUser(user)+"</User>"), nil
	case "ListUserPolicies":
		return c.pageOf(form, action, "PolicyNames", slices.Sorted(maps.Keys(policies)), func(name string) string { return name }), nil
	case "GetUserPolicy":
		if !held {
			return nil, missing("The user policy with name " + name)
		}
		return inner("GetUserPolicyResponse", "GetUserPolicyResult", "<UserName>x</UserName><PolicyName>"+name+"</PolicyName><PolicyDocument>"+url.PathEscape(document)+"</PolicyDocument>"), nil
	case "PutUserPolicy":
		size := len(form.Get("PolicyDocument"))
		for other, document := range policies {
			if other != name {
				size += len(document)
			}
		}
		if size > 2048 {
			return nil, &awsError{http.StatusConflict, "LimitExceeded", "Maximum policy size of 2048 bytes exceeded for user " + path.Base(user)}
		}
		policies[name] = form.Get("PolicyDocument")
	case "DeleteUserPolicy":
		if !held {
			return nil, missing("The user policy with name " + name)
		}
		delete(policies, name)
	default:
		return nil, &awsError{http.StatusBadRequest, "InvalidAction", action}
	}
	return inner(action+"Response", action+"Result", ""), nil
}

func describeUser(arn string) string {
	return "<Arn>" + arn + "</Arn><UserName>" + path.Base(arn) + "</UserName><Path>/</Path><UserId>x</UserId><CreateDate>2026-01-01T00:00:00Z</CreateDate>"
}

type element struct {
	XMLName xml.Name
	Inner   string `xml:",innerxml"`
}

func inner(response, result, body string) element {
	return element{xml.Name{Local: response}, "<" + result + ">" + body + "</" + result + ">"}
}

// pageOf gives a page of an IAM list, whose marker is the index of the next item.
func (c *cloud) pageOf(form url.Values, action, list string, items []string, describe func(string) string) element {
	from, _ := strconv.Atoi(form.Get("Marker"))
	end := min(len(items), from+c.limit(form, "MaxItems", 1000))
	var body strings.Builder
	for _, item := range items[from:end] {
		body.WriteString("<member>" + describe(item) + "</member>")
	}
	more := "<IsTruncated>false</IsTruncated>"
	if end < len(items) {
		more = "<IsTruncated>true</IsTruncated><Marker>" + strconv.Itoa(end) + "</Marker>"
	}
	return inner(action+"Response", action+"Result", "<"+list+">"+body.String()+"</"+list+">"+more)
}
