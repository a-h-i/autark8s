// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import "testing"

func TestABucketNamedLikeANumberIsWrittenAsText(t *testing.T) {
	text, err := proposedSettings(nil, "ci", testAge("ci"), &S3State{Bucket: "20261227", Endpoint: "https://s3.example.com", Region: "region-1"})
	if err != nil {
		t.Errorf("the project's own check refuses what was written: %v\n%s", err, text)
	}
}
