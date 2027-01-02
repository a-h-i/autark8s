// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Hosts maps each control plane to its host. The local server is named after the node, remote ones after their host.
type APIProxy struct {
	Cluster, Host string
	Hosts         map[string]string
}

func (p APIProxy) servers() (map[string]string, error) {
	servers := make(map[string]string)
	seen := make(map[string]bool)
	for node, host := range p.Hosts {
		if node == "" || host == "" || p.Cluster == "" {
			return nil, errors.New("missing proxy topology")
		}
		if seen[host] {
			return nil, fmt.Errorf("control planes share host %s", host)
		}
		seen[host] = true
		server := host
		if host == p.Host {
			server = node
		}
		if servers[server] != "" {
			return nil, fmt.Errorf("ambiguous proxy server %s", server)
		}
		servers[server] = node
	}
	if !seen[p.Host] {
		return nil, errors.New("observer host has no control plane")
	}
	return servers, nil
}

var (
	defaultChecks = regexp.MustCompile(`^default-server inter ([0-9]+(?:ms|s)) fall ([0-9]+) rise 1$`)
	override      = regexp.MustCompile(`(^| )(default-server|inter|fastinter|downinter|fall|rise|timeout check|spread-checks)( |$)`)
)

// Without timeout check HAProxy allows one inter for each attempt, then waits another inter.
func DetectionMargin(config string) (time.Duration, error) {
	var margin time.Duration
	for line := range strings.Lines(config) {
		text, _, _ := strings.Cut(line, "#")
		text = strings.Join(strings.Fields(text), " ")
		if !override.MatchString(text) {
			continue
		}
		match := defaultChecks.FindStringSubmatch(text)
		if match == nil || margin != 0 {
			return 0, errors.New("unsupported HAProxy check settings")
		}
		interval, err := time.ParseDuration(match[1])
		fall, e := strconv.ParseUint(match[2], 10, 32)
		if err != nil || interval <= 0 || e != nil || fall == 0 || interval > time.Duration(1<<63-1)/2/time.Duration(fall) {
			return 0, errors.New("invalid HAProxy check settings")
		}
		margin = 2 * interval * time.Duration(fall)
	}
	if margin == 0 {
		return 0, errors.New("missing HAProxy check settings")
	}
	return margin, nil
}

type journalEntry struct {
	Cursor     string `json:"__CURSOR"`
	Micros     int64  `json:"__MONOTONIC_TIMESTAMP,string"`
	Process    string `json:"_COMM"`
	PID        string `json:"_PID"`
	Invocation string `json:"_SYSTEMD_INVOCATION_ID"`
	Message    string `json:"MESSAGE"`
}

func (e journalEntry) request(backend string) bool {
	prefix := "] kubernetes " + backend
	return e.Process == "haproxy" && (strings.Contains(e.Message, prefix+"/") || strings.Contains(e.Message, prefix+"_here/"))
}

func (p APIProxy) RequestCursor(raw string) (string, error) {
	var cursor string
	for line := range strings.Lines(raw) {
		var e journalEntry
		if json.Unmarshal([]byte(line), &e) != nil {
			return "", errors.New("invalid journal cursor")
		}
		if e.request("kubernetes_" + p.Cluster) {
			cursor = e.Cursor
		}
	}
	if cursor == "" {
		return "", errors.New("no Kubernetes request in journal")
	}
	return cursor, nil
}

type apiEvent struct {
	at            time.Duration
	server, state string
}

func (e journalEntry) transition(backend string) (apiEvent, error) {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(e.Message, "Backup "), "Server "+backend+"/")
	if !ok {
		return apiEvent{}, nil
	}
	server, detail, ok := strings.Cut(rest, " is ")
	state, _, comma := strings.Cut(detail, ",")
	if !ok || !comma || (state != "DOWN" && state != "UP") {
		return apiEvent{}, errors.New("unrecognized HAProxy transition")
	}
	return apiEvent{time.Duration(e.Micros) * time.Microsecond, server, state}, nil
}

// The two cursors are HAProxy requests recorded outside the upgrade, on the same host.
func apiEvents(raw, first, last, backend string) ([]apiEvent, error) {
	if first == "" || last == "" || first == last {
		return nil, errors.New("need distinct journal cursors")
	}
	var events []apiEvent
	var start journalEntry
	var previous int64
	for line := range strings.Lines(raw) {
		var e journalEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil || e.Micros <= 0 || e.Message == "" {
			return nil, errors.New("invalid journal entry")
		}
		if start.Cursor == "" {
			if e.Cursor != first || e.Process != "haproxy" {
				return nil, errors.New("missing HAProxy start cursor")
			}
			start = e
		}
		if e.Micros < previous {
			return nil, errors.New("journal clock went backwards")
		}
		previous = e.Micros
		msg := strings.ToLower(e.Message)
		if strings.Contains(msg, "reload") {
			return nil, errors.New("HAProxy reload during upgrade")
		}
		if strings.Contains(msg, "suppressed") {
			return nil, errors.New("journal suppressed messages")
		}
		if e.Process != "haproxy" {
			if e.Process == "systemd-journal" {
				continue
			}
			return nil, errors.New("unexpected journal source")
		}
		if e.PID == "" || e.Invocation == "" || e.PID != start.PID || e.Invocation != start.Invocation {
			return nil, errors.New("HAProxy worker changed")
		}
		if e.Cursor == first || e.Cursor == last {
			if !e.request(backend) {
				return nil, errors.New("missing Kubernetes bounding request")
			}
		}
		if e.Cursor == last {
			return events, nil
		}
		event, err := e.transition(backend)
		if err != nil {
			return nil, err
		}
		if event.state != "" {
			events = append(events, event)
		}
	}
	return nil, errors.New("missing HAProxy end cursor")
}

func (p APIProxy) CheckJournal(raw, first, last string, margin time.Duration) error {
	servers, err := p.servers()
	if err != nil {
		return err
	}
	events, err := apiEvents(raw, first, last, "kubernetes_"+p.Cluster)
	if err != nil {
		return err
	}
	if margin <= 0 {
		return errors.New("need a positive detection margin")
	}
	var down, lastUpNode string
	var lastUp time.Duration
	recovered := make(map[string]bool)
	for _, event := range events {
		node := servers[event.server]
		if node == "" {
			return errors.New("unknown server in Kubernetes backend")
		}
		if event.state == "DOWN" {
			if down != "" {
				return fmt.Errorf("API outages overlap on %s and %s", down, node)
			}
			if lastUpNode != "" && lastUpNode != node && event.at-lastUp <= margin {
				return fmt.Errorf("gap %s before %s went DOWN, need more than %s", event.at-lastUp, node, margin)
			}
			down = node
			continue
		}
		if down != node {
			return fmt.Errorf("%s UP without DOWN", node)
		}
		down = ""
		lastUp, lastUpNode = event.at, node
		recovered[node] = true
	}
	if down != "" {
		return fmt.Errorf("%s still DOWN", down)
	}
	for node := range p.Hosts {
		if !recovered[node] {
			return fmt.Errorf("%s never went DOWN", node)
		}
	}
	return nil
}

func (p APIProxy) Validate() error {
	_, err := p.servers()
	return err
}
