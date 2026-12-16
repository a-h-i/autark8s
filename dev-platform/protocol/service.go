// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"net/url"
	"time"
)

// ServiceKind names what a service stands in for. A namespace runs at most one service of each kind.
type ServiceKind string

// ServiceDNS is the namespace's DNS server: its resolver, and the server of its zones.
const ServiceDNS ServiceKind = "dns"

// ServiceGit is the namespace's Git service: the Git host its repositories are pushed to and read from, over SSH.
const ServiceGit ServiceKind = "git"

// ServiceACME is the namespace's ACME service: it issues certificates under the user's CA for names under the
// namespace's suffix.
const ServiceACME ServiceKind = "acme"

// ServiceS3 is the namespace's object storage: buckets over S3 and HTTPS, at names under the namespace's suffix.
const ServiceS3 ServiceKind = "s3"

// ServiceRegistry is the namespace's OCI registry, over HTTPS at a name under the namespace's suffix: it holds what is
// pushed to it, and mirrors the public registries.
const ServiceRegistry ServiceKind = "registry"

// ServiceOIDC is the namespace's identity provider: an OIDC issuer over HTTPS that signs in the users its owner names.
const ServiceOIDC ServiceKind = "oidc"

// ServiceKinds are every kind of service the engine runs.
var ServiceKinds = []ServiceKind{ServiceDNS, ServiceGit, ServiceACME, ServiceS3, ServiceRegistry, ServiceOIDC}

// MaxZoneName is the longest a zone's name may be.
const MaxZoneName = 253

// TSIGAlgorithm is the algorithm of a DNS service's TSIG key.
const TSIGAlgorithm = "hmac-sha256"

// ServiceState is the state of a service's unit now. A client accepts a state it does not know.
type ServiceState string

const (
	ServiceRunning  ServiceState = "running"
	ServiceStarting ServiceState = "starting"
	ServiceStopping ServiceState = "stopping"
	ServiceStopped  ServiceState = "stopped"
	ServiceFailed   ServiceState = "failed"
)

// TSIGKey is the key a DNS service accepts dynamic updates signed with.
type TSIGKey struct {
	Name      string `json:"name"`
	Algorithm string `json:"algorithm"`
	// Secret is the key's base64 secret; only GET of one service carries it.
	Secret string `json:"secret,omitempty"`
}

// AccessKey is the key pair an S3 service's requests are signed with.
type AccessKey struct {
	ID string `json:"id"`
	// Secret is the pair's secret; only GET of one service carries it.
	Secret string `json:"secret,omitempty"`
}

// Credential is the user and password a registry takes a push or a delete with.
type Credential struct {
	User string `json:"user"`
	// Password is the user's password; only GET of one service carries it.
	Password string `json:"password,omitempty"`
}

// Service is a service of a namespace, run as a container in a unit of the user's systemd session.
type Service struct {
	Namespace string       `json:"namespace"`
	Kind      ServiceKind  `json:"kind"`
	State     ServiceState `json:"state"`
	Unit      string       `json:"unit"`
	// Files is the folder of the service's files.
	Files string `json:"files"`
	// Image is the container image, pinned by digest.
	Image string `json:"image"`
	// Address is where the service listens: the namespace's first gateway and a high port.
	Address string `json:"address"`
	// Zones are the DNS service's zones, by name.
	Zones []string `json:"zones,omitempty"`
	// Key is the DNS service's TSIG key.
	Key *TSIGKey `json:"key,omitempty"`
	// KnownHosts is the Git service's line for an SSH client's known_hosts file.
	KnownHosts string `json:"known_hosts,omitempty"`
	// Directory is the URL of the ACME service's directory.
	Directory string `json:"directory,omitempty"`
	// Root is the root in PEM that the ACME service's certificates, its own endpoint's included, and the OIDC service's
	// certificate chain to.
	Root string `json:"root,omitempty"`
	// Endpoint is the S3 service's URL; a bucket is at a path of it, and at its own name under its host. Or the
	// registry's.
	Endpoint string `json:"endpoint,omitempty"`
	// AccessKey is the S3 service's key pair.
	AccessKey *AccessKey `json:"access_key,omitempty"`
	// Credential is what the registry takes a push or a delete with.
	Credential *Credential `json:"credential,omitempty"`
	// Issuer is the URL of the OIDC service's issuer, as a client is configured with it.
	Issuer string `json:"issuer,omitempty"`
	// CertificateEnds is when the certificate an HTTPS service took from the ACME service ends.
	CertificateEnds *time.Time `json:"certificate_ends,omitempty"`
	// Made are the kinds of service this start made for the one it started.
	Made []ServiceKind `json:"made,omitempty"`
}

// ServiceList is the answer to GET /v1/services.
type ServiceList struct {
	Services []Service `json:"services"`
}

// ZoneList is the answer to GET /v1/namespaces/{name}/zones.
type ZoneList struct {
	Zones []string `json:"zones"`
}

// ServicesPath is the path of every service; ?namespace= keeps one namespace's.
const ServicesPath = "/v1/services"

// ServicePath is the path of a namespace's service of a kind.
func ServicePath(namespace string, kind ServiceKind) string {
	return NamespacePath(namespace) + "/services/" + url.PathEscape(string(kind))
}

// ServiceStartPath is the path that starts a service, recording it first when it is missing.
func ServiceStartPath(namespace string, kind ServiceKind) string {
	return ServicePath(namespace, kind) + "/start"
}

// ServiceStopPath is the path that stops a service.
func ServiceStopPath(namespace string, kind ServiceKind) string {
	return ServicePath(namespace, kind) + "/stop"
}

// ZonesPath is the path of a namespace's zones.
func ZonesPath(namespace string) string {
	return NamespacePath(namespace) + "/zones"
}

// ZonePath is the path of one of a namespace's zones.
func ZonePath(namespace, zone string) string {
	return ZonesPath(namespace) + "/" + url.PathEscape(zone)
}

// GitAccess is what a Git key may do with every repository of its namespace.
type GitAccess string

const (
	GitRead  GitAccess = "read"
	GitWrite GitAccess = "write"
)

// MaxRepositoryName is the longest a repository's name may be.
const MaxRepositoryName = 100

// Repository is a repository of a namespace's Git service.
type Repository struct {
	Name string `json:"name"`
	// URL is where a client pushes to and clones from.
	URL string `json:"url"`
}

// RepositoryList is the answer to GET /v1/namespaces/{name}/repositories, and to a repository's PUT and DELETE.
type RepositoryList struct {
	Repositories []Repository `json:"repositories"`
}

// GitKeySpec is the body of PUT /v1/namespaces/{name}/git-keys/{key}.
type GitKeySpec struct {
	// Key is one public key, as a line of an authorized_keys file.
	Key    string    `json:"key"`
	Access GitAccess `json:"access"`
}

// GitKey is a key of a namespace's Git service.
type GitKey struct {
	Name   string    `json:"name"`
	Key    string    `json:"key"`
	Access GitAccess `json:"access"`
	// Fingerprint is the key's SHA256 fingerprint, as ssh-keygen -l prints it.
	Fingerprint string `json:"fingerprint"`
}

// GitKeyList is the answer to GET /v1/namespaces/{name}/git-keys, and to a key's PUT and DELETE.
type GitKeyList struct {
	Keys []GitKey `json:"keys"`
}

// RepositoriesPath is the path of a namespace's repositories.
func RepositoriesPath(namespace string) string {
	return NamespacePath(namespace) + "/repositories"
}

// RepositoryPath is the path of one of a namespace's repositories.
func RepositoryPath(namespace, name string) string {
	return RepositoriesPath(namespace) + "/" + url.PathEscape(name)
}

// GitKeysPath is the path of a namespace's Git keys.
func GitKeysPath(namespace string) string {
	return NamespacePath(namespace) + "/git-keys"
}

// GitKeyPath is the path of one of a namespace's Git keys.
func GitKeyPath(namespace, name string) string {
	return GitKeysPath(namespace) + "/" + url.PathEscape(name)
}

// Versioning is whether a bucket keeps the earlier versions of its objects.
type Versioning string

const (
	// VersioningOff is a bucket whose versioning was never turned on; a request cannot ask for it.
	VersioningOff       Versioning = "off"
	VersioningOn        Versioning = "on"
	VersioningSuspended Versioning = "suspended"
)

// Bucket is a bucket of a namespace's S3 service.
type Bucket struct {
	Name       string     `json:"name"`
	Versioning Versioning `json:"versioning"`
	ObjectLock bool       `json:"object_lock"`
}

// BucketList is the answer to GET /v1/namespaces/{name}/buckets, and to a bucket's PUT and DELETE.
type BucketList struct {
	Buckets []Bucket `json:"buckets"`
}

// BucketSpec is the body of PUT /v1/namespaces/{name}/buckets/{bucket}.
type BucketSpec struct {
	ObjectLock bool `json:"object_lock"`
}

// BucketVersioning is the body of PUT /v1/namespaces/{name}/buckets/{bucket}/versioning.
type BucketVersioning struct {
	Versioning Versioning `json:"versioning"`
}

// BucketsPath is the path of a namespace's buckets.
func BucketsPath(namespace string) string {
	return NamespacePath(namespace) + "/buckets"
}

// BucketPath is the path of one of a namespace's buckets.
func BucketPath(namespace, name string) string {
	return BucketsPath(namespace) + "/" + url.PathEscape(name)
}

// BucketVersioningPath is the path of a bucket's versioning.
func BucketVersioningPath(namespace, name string) string {
	return BucketPath(namespace, name) + "/versioning"
}

// UserSpec is the body of PUT /v1/namespaces/{name}/users/{user}.
type UserSpec struct {
	// Roles are the user's roles; a token of a user with none carries no roles claim.
	Roles []string `json:"roles,omitempty"`
	// Email is the user's email address, which its tokens call verified.
	Email string `json:"email,omitempty"`
}

// User is a user a namespace's OIDC service signs in.
type User struct {
	Name  string   `json:"name"`
	Roles []string `json:"roles,omitempty"`
	Email string   `json:"email,omitempty"`
}

// UserList is the answer to GET /v1/namespaces/{name}/users, and to a user's PUT and DELETE.
type UserList struct {
	Users []User `json:"users"`
}

// UsersPath is the path of the users of a namespace's OIDC service.
func UsersPath(namespace string) string {
	return NamespacePath(namespace) + "/users"
}

// UserPath is the path of one of those users.
func UserPath(namespace, name string) string {
	return UsersPath(namespace) + "/" + url.PathEscape(name)
}
