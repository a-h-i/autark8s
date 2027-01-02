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

// Status identifies the local etcd member and its leader, or why the read failed.
type Status struct {
	Member, Leader string
	Learner        bool
	Err            error
}

const noID = "0000000000000000"

var (
	memberID   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	errStatus  = errors.New("talosctl's answer is not the status of one etcd member")
	errMembers = errors.New("talosctl's answer is not a list of etcd members")
)

var title = regexp.MustCompile(`\S+(?: \S+)*`)

// tableRows cuts each row inside the three spaces of padding before the next column.
func tableRows(table string) []map[string]string {
	header, body, _ := strings.Cut(strings.TrimSpace(table), "\n")
	titles := title.FindAllStringIndex(header, -1)
	var rows []map[string]string
	for row := range strings.SplitSeq(body, "\n") {
		cells := make(map[string]string, len(titles))
		for i, span := range titles {
			name := header[span[0]:span[1]]
			if _, duplicate := cells[name]; duplicate {
				return nil
			}
			start, end := max(0, span[0]-1), len(row)
			if i+1 < len(titles) {
				end = min(end, titles[i+1][0]-1)
			}
			cells[name] = strings.TrimSpace(row[min(start, end):end])
		}
		rows = append(rows, cells)
	}
	return rows
}

// readStatus reads one row of talosctl etcd status.
func readStatus(table string) (Status, error) {
	rows := tableRows(table)
	if len(rows) != 1 {
		return Status{}, errStatus
	}
	row := rows[0]
	status := Status{Member: row["MEMBER"], Leader: row["LEADER"], Learner: row["LEARNER"] == "true"}
	if !memberID.MatchString(status.Member) || status.Member == noID || !memberID.MatchString(status.Leader) ||
		(row["LEARNER"] != "true" && row["LEARNER"] != "false") {
		return Status{}, errStatus
	}
	if status.Leader == noID {
		status.Leader = ""
	}
	return status, nil
}

// readVoters returns the sorted IDs of all voters in one talosctl etcd members answer.
func readVoters(table string) ([]string, error) {
	seen := map[string]bool{}
	var voters []string
	for _, row := range tableRows(table) {
		id := row["ID"]
		if !memberID.MatchString(id) || id == noID || seen[id] {
			return nil, errMembers
		}
		seen[id] = true
		switch row["LEARNER"] {
		case "false":
			voters = append(voters, id)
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
