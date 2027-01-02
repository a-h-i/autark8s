// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Member struct {
	Node, ID, Host string
	Learner        bool
}

type Status struct {
	Node, Member, Leader      string
	Index, Term, Applied      uint64
	Learner                   bool
	Protocol, Storage, Errors string
}

var ErrColumns = errors.New("unknown etcd columns")

var (
	column   = regexp.MustCompile(` {3,}`)
	memberID = regexp.MustCompile(`^[0-9a-f]{16}$`)
	name     = regexp.MustCompile(`^[a-zA-Z0-9_:.%-]+$`)
	size     = regexp.MustCompile(`^[0-9]+(\.[0-9]+)? [kMGTPE]?B$`)
	used     = regexp.MustCompile(`^[0-9]+(\.[0-9]+)? [kMGTPE]?B \([0-9]+\.[0-9]{2}%\)$`)
	version  = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

func rows(raw, header string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("no etcd table")
	}
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if !slices.Equal(column.Split(strings.TrimRight(lines[0], " "), -1), strings.Split(header, "|")) {
		return nil, ErrColumns
	}
	if len(lines) == 1 {
		return nil, errors.New("no etcd rows")
	}
	return lines[1:], nil
}

func urls(field string) bool {
	for item := range strings.SplitSeq(field, ",") {
		u, err := url.Parse(item)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Port() == "" {
			return false
		}
	}
	return true
}

func Members(raw string) ([]Member, error) {
	lines, err := rows(raw, "NODE|ID|HOSTNAME|PEER URLS|CLIENT URLS|LEARNER")
	if err != nil {
		return nil, err
	}
	var result []Member
	for i, line := range lines {
		fields := column.Split(strings.TrimRight(line, " "), -1)
		if len(fields) > 6 {
			return nil, ErrColumns
		}
		if len(fields) != 6 || !name.MatchString(fields[0]) || !memberID.MatchString(fields[1]) || !name.MatchString(fields[2]) ||
			!urls(fields[3]) || !urls(fields[4]) || (fields[5] != "true" && fields[5] != "false") {
			return nil, fmt.Errorf("invalid etcd member row %d", i+1)
		}
		result = append(result, Member{fields[0], fields[1], fields[2], fields[5] == "true"})
	}
	return result, nil
}

func EtcdStatus(raw string) (Status, error) {
	lines, err := rows(raw, "NODE|MEMBER|DB SIZE|IN USE|LEADER|RAFT INDEX|RAFT TERM|RAFT APPLIED INDEX|LEARNER|PROTOCOL|STORAGE|ERRORS")
	if err != nil {
		return Status{}, err
	}
	if len(lines) != 1 {
		return Status{}, errors.New("expected one etcd status row")
	}
	f := column.Split(strings.TrimRight(lines[0], " "), -1)
	if len(f) > 12 {
		return Status{}, ErrColumns
	}
	if len(f) == 11 {
		f = append(f, "")
	}
	bad := errors.New("invalid etcd status row")
	if len(f) != 12 || !name.MatchString(f[0]) || !memberID.MatchString(f[1]) || !size.MatchString(f[2]) ||
		!used.MatchString(f[3]) || !memberID.MatchString(f[4]) || (f[8] != "true" && f[8] != "false") ||
		!version.MatchString(f[9]) || !version.MatchString(f[10]) {
		return Status{}, bad
	}
	index, e1 := strconv.ParseUint(f[5], 10, 64)
	term, e2 := strconv.ParseUint(f[6], 10, 64)
	applied, e3 := strconv.ParseUint(f[7], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return Status{}, bad
	}
	return Status{f[0], f[1], f[4], index, term, applied, f[8] == "true", f[9], f[10], f[11]}, nil
}
