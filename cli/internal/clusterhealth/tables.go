// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clusterhealth

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Status identifies the local etcd member and its leader, empty during an election.
type Status struct {
	Member, Leader string
	Learner        bool
}

const noID = "0000000000000000"

var (
	memberID   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	errStatus  = errors.New("talosctl's answer is not the status of one etcd member")
	errMembers = errors.New("talosctl's answer is not a list of etcd members")
)

// ReadStatus reads one row of talosctl etcd status from the address asked.
func ReadStatus(address, table string) (Status, error) {
	header, row, _ := strings.Cut(strings.TrimSpace(table), "\n")
	if strings.Join(strings.Fields(header), " ") != "NODE MEMBER DB SIZE IN USE LEADER RAFT INDEX RAFT TERM RAFT APPLIED INDEX LEARNER PROTOCOL STORAGE ERRORS" || strings.Contains(row, "\n") {
		return Status{}, errStatus
	}
	// The two sizes take two words each and the percentage takes one.
	fields := strings.Fields(row)
	if len(fields) < 14 || fields[0] != address || !memberID.MatchString(fields[1]) || fields[1] == noID ||
		!memberID.MatchString(fields[7]) || (fields[11] != "true" && fields[11] != "false") {
		return Status{}, errStatus
	}
	status := Status{Member: fields[1], Leader: fields[7], Learner: fields[11] == "true"}
	if status.Leader == noID {
		status.Leader = ""
	}
	return status, nil
}

// readVoters returns the sorted IDs of all voters in one talosctl etcd members answer.
func readVoters(address, table string) ([]string, error) {
	header, rows, _ := strings.Cut(strings.TrimSpace(table), "\n")
	if strings.Join(strings.Fields(header), " ") != "NODE ID HOSTNAME PEER URLS CLIENT URLS LEARNER" {
		return nil, errMembers
	}
	seen := map[string]bool{}
	var voters []string
	for row := range strings.SplitSeq(rows, "\n") {
		fields := strings.Fields(row)
		// An unstarted member can lack both the hostname and the client URLs.
		if len(fields) < 4 || len(fields) > 6 || fields[0] != address || !memberID.MatchString(fields[1]) || fields[1] == noID || seen[fields[1]] {
			return nil, errMembers
		}
		seen[fields[1]] = true
		switch fields[len(fields)-1] {
		case "false":
			voters = append(voters, fields[1])
		case "true":
		default:
			return nil, errMembers
		}
	}
	if len(voters) == 0 {
		return nil, errMembers
	}
	slices.Sort(voters)
	return voters, nil
}
