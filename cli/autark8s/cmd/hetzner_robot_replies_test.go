// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"
)

// robotReplies is the Robot a fake imitates where the live one contradicts its documentation.
type robotReplies string

const (
	documentedReplies robotReplies = "documented"
	observedReplies   robotReplies = "observed"
	robotRepliesEnv                = "ROBOT_REPLIES"
)

var allRobotReplies = []robotReplies{documentedReplies, observedReplies}

// pickRobotReplies picks at random, unless ROBOT_REPLIES names the replies.
func pickRobotReplies(t *testing.T) robotReplies {
	t.Helper()
	if set := os.Getenv(robotRepliesEnv); set != "" {
		if !slices.Contains(allRobotReplies, robotReplies(set)) {
			t.Fatalf("%s=%s, want one of %v", robotRepliesEnv, set, allRobotReplies)
		}
		return robotReplies(set)
	}
	picked := allRobotReplies[rand.IntN(len(allRobotReplies))]
	t.Logf("fake Robot gives the %s replies, repeat with %s=%s", picked, robotRepliesEnv, picked)
	return picked
}

// eachRobotReplies runs a test once against each Robot.
func eachRobotReplies(t *testing.T, test func(t *testing.T, replies robotReplies)) {
	t.Helper()
	for _, replies := range allRobotReplies {
		t.Run(string(replies), func(t *testing.T) {
			t.Setenv(robotRepliesEnv, string(replies))
			test(t, replies)
		})
	}
}
