// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

func versionOf(t *testing.T, tag string) version {
	t.Helper()
	v, err := parseVersion(tag)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// listing is GitHub's list, in no order: a tag marked draft: or pre: is one.
func listing(tags ...string) []release.Release {
	var out []release.Release
	for _, tag := range tags {
		draft, isDraft := strings.CutPrefix(tag, "draft:")
		pre, isPre := strings.CutPrefix(draft, "pre:")
		out = append(out, release.Release{Tag: pre, Draft: isDraft, Prerelease: isPre})
	}
	return out
}

func TestReleasesAreOrderedByTheirNumbersThenTheirPreRelease(t *testing.T) {
	t.Parallel()
	ordered := []string{"v0.9.0", "v0.10.0-alpha", "v0.10.0-alpha.1", "v0.10.0-beta", "v0.10.0-rc.2", "v0.10.0-rc.10", "v0.10.0-rc.final", "v0.10.0", "v0.10.1", "v1.0.0-1", "v1.0.0-rc.1", "v1.0.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			got, want := versionOf(t, a).compare(versionOf(t, b)), 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got != want {
				t.Errorf("%s against %s is %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestAnUpdateTakesEveryFullReleaseUpToItsTarget(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		from, to  string
		listed    []release.Release
		snapshots []string
		want      []string
		refused   string
	}{
		"in order, however listed": {from: "v0.9.0", to: "v0.11.0", listed: listing("v0.11.0", "v0.9.0", "v0.10.1", "v0.10.0", "v0.12.0", "v0.8.0"),
			want: []string{"v0.10.0", "v0.10.1", "v0.11.0"}},
		"the next one": {from: "v0.1.0", to: "v0.1.1", listed: listing("v0.1.0", "v0.1.1"), want: []string{"v0.1.1"}},
		"no draft, no pre-release, no other tag": {from: "v0.1.0", to: "v0.5.0", listed: listing("draft:v0.2.0", "pre:v0.3.0", "v0.4.0-rc.1", "dev-platform/v0.4.0", "v0.5.0"),
			want: []string{"v0.5.0"}},
		"to a release candidate": {from: "v0.1.0", to: "v0.3.0-rc.1", listed: listing("v0.1.0", "v0.2.0", "pre:v0.3.0-rc.1", "v0.3.0"), want: []string{"v0.2.0", "v0.3.0-rc.1"}},
		"from a release candidate to its release": {from: "v0.2.0-rc.1", to: "v0.2.0", listed: listing("v0.2.0", "pre:v0.2.0-rc.1"), snapshots: []string{"v0.2.0"},
			want: []string{"v0.2.0"}},
		"a missing release without a step":            {from: "v0.1.0", to: "v0.3.0", listed: listing("v0.1.0", "v0.3.0"), want: []string{"v0.3.0"}},
		"missing releases with steps, not on the way": {from: "v0.2.0", to: "v0.3.0", listed: listing("v0.3.0"), snapshots: []string{"v0.1.0", "v0.2.0", "v0.4.0"}, want: []string{"v0.3.0"}},
		"a missing release with a step": {from: "v0.1.0", to: "v0.4.0", listed: listing("v0.4.0", "v0.1.0", "v0.3.0"), snapshots: []string{"v0.2.0"},
			refused: "v0.2.0 is not listed on GitHub any more; it falls between v0.1.0 and v0.3.0"},
		"a drafted release with a step": {from: "v0.1.0", to: "v0.3.0", listed: listing("v0.1.0", "draft:v0.2.0", "v0.3.0"), snapshots: []string{"v0.2.0"},
			refused: "v0.2.0 is not listed on GitHub any more; it falls between v0.1.0 and v0.3.0"},
		"missing at both ends": {from: "v0.1.0", to: "v0.2.0", snapshots: []string{"v0.2.0"},
			refused: "v0.2.0 is not listed on GitHub any more; it falls between no earlier release and no later release"},
	} {
		got, err := versionsBetween(versionOf(t, c.from), versionOf(t, c.to), c.listed, c.snapshots)
		if c.refused != "" {
			if err == nil || err.Error() != c.refused {
				t.Errorf("%s: got %v, %v, want %s", name, got, err, c.refused)
			}
		} else if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, %v, want %v", name, got, err, c.want)
		}
	}
}

func TestTheTargetIsTheNewestFullReleaseOrTheOneAskedForAndNeverOlder(t *testing.T) {
	t.Parallel()
	all := listing("v0.2.0", "v0.10.0", "v0.9.0", "pre:v0.11.0-rc.1", "pre:v0.12.0", "draft:v0.13.0", "v0.14.0-rc.1", "nightly")
	for name, c := range map[string]struct {
		to, current string
		listed      []release.Release
		want        string
		refused     string
	}{
		"the newest":                     {current: "v0.2.0", listed: all, want: "v0.10.0"},
		"already on the newest":          {current: "v0.10.0", listed: all, want: "v0.10.0"},
		"on a candidate past the newest": {current: "v0.11.0-rc.1", listed: all, want: "v0.11.0-rc.1"},
		"no full release":                {current: "v0.2.0", listed: listing("pre:v0.3.0", "draft:v0.4.0"), refused: "GitHub lists no full release of autark8s"},
		"asked for":                      {to: "v0.9.0", current: "v0.2.0", listed: all, want: "v0.9.0"},
		"a candidate asked for":          {to: "v0.11.0-rc.1", current: "v0.2.0", listed: all, want: "v0.11.0-rc.1"},
		"the pinned one asked for":       {to: "v0.9.0", current: "v0.9.0", listed: all, want: "v0.9.0"},
		"an older one asked for":         {to: "v0.2.0", current: "v0.9.0", listed: all, refused: "--to: v0.2.0 is older than the pinned v0.9.0; update only moves forward"},
		"one that is not listed":         {to: "v0.9.1", current: "v0.2.0", listed: all, refused: "--to: GitHub lists no release v0.9.1"},
		"a draft asked for":              {to: "v0.13.0", current: "v0.2.0", listed: all, refused: "--to: GitHub lists no release v0.13.0"},
		"no release's tag":               {to: "latest", current: "v0.2.0", listed: all, refused: "--to: "},
	} {
		got, err := chooseTarget(c.to, versionOf(t, c.current), c.listed)
		if c.refused != "" {
			if err == nil || !strings.HasPrefix(err.Error(), c.refused) {
				t.Errorf("%s: got %v, %v, want %s", name, got, err, c.refused)
			}
		} else if err != nil || got.tag != c.want {
			t.Errorf("%s: got %v, %v, want %s", name, got, err, c.want)
		}
	}
}

func TestACandidateTakesTheStepsOfItsReleaseUnlessItHasItsOwn(t *testing.T) {
	t.Parallel()
	own, released := []Step{AddFile{Path: "of the candidate"}}, []Step{AddFile{Path: "of the release"}}
	snapshots := Snapshots{"v0.2.0-rc.2": {Steps: own}, "v0.2.0": {Steps: released}}
	for tag, want := range map[string][]Step{"v0.2.0": released, "v0.2.0-rc.1": released, "v0.2.0-rc.2": own, "v0.2.1": nil, "v0.2.1-rc.1": nil, "nightly": nil} {
		if got := snapshots.For(tag).Steps; !slices.Equal(got, want) {
			t.Errorf("%s has the steps %v, want %v", tag, got, want)
		}
	}
}

func TestAPropertyOfASnapshotHoldsFromItsReleaseOn(t *testing.T) {
	t.Parallel()
	o := Options{Snapshots: Snapshots{"v0.1.0": {}, "v0.2.0": {EmbeddedTools: true}, "v0.2.1": {RaisesVersions: true}}}
	for tag, want := range map[string]struct{ embeds, raises bool }{
		"v0.1.9": {}, "v0.2.0-rc.1": {embeds: true}, "v0.2.0": {embeds: true}, "v0.2.1-rc.1": {true, true}, "v0.10.0": {true, true}, "nightly": {},
	} {
		if embeds, raises := o.Snapshots.embedsTools(tag), o.raises(&state{Target: tag}, tag); embeds != want.embeds || raises != want.raises {
			t.Errorf("%s: embeds the tools %v, raises the versions %v, want %+v", tag, embeds, raises, want)
		}
	}
	// A raised value would meet the merges of the releases after it.
	if o.raises(&state{Target: "v0.10.0"}, "v0.3.0") {
		t.Error("a release before the target raises the versions")
	}
}

func TestAnUpdateEndsAtTheFirstVersionDeployedOnItsOwn(t *testing.T) {
	t.Parallel()
	o := Options{Snapshots: Snapshots{"v0.2.0": {DeployAlone: true}, "v0.3.0": {DeployAlone: true}}}
	if got := o.last([]string{"v0.1.0", "v0.2.0", "v0.3.0", "v0.4.0"}, "v0.4.0"); got != "v0.2.0" {
		t.Errorf("ends at %s, want v0.2.0", got)
	}
	if got := o.last([]string{"v0.4.0", "v0.5.0"}, "v0.5.0"); got != "v0.5.0" {
		t.Errorf("ends at %s, want the target", got)
	}
	var out strings.Builder
	o.Out = &out
	st := &state{Branch: "deps/autark8s", Target: "v0.3.0", Pending: &pending{}}
	if o.committed(st, "v0.1.0") || !o.committed(st, "v0.2.0") || o.committed(st, "v0.3.0") {
		t.Error("only a version before the target that is deployed on its own ends the update")
	}
	if !slices.Equal(st.Taken, []string{"v0.1.0", "v0.2.0", "v0.3.0"}) || st.Pending != nil {
		t.Errorf("the state holds %+v", st)
	}
	want := "committed v0.1.0\ncommitted v0.2.0\nv0.2.0 must be deployed on its own, so the update ends here, short of v0.3.0: merge deps/autark8s, deploy v0.2.0 by its release notes, then run update again for the rest\ncommitted v0.3.0\n"
	if out.String() != want {
		t.Errorf("printed\n%swant\n%s", out.String(), want)
	}
}

func TestOnlyABuildOfTheTargetIsItsCLI(t *testing.T) {
	t.Parallel()
	for stamp, want := range map[string]bool{"v0.2.0": true, "0.2.0": true, "v0.2.0-rc.1": false, "v0.2.1": false, "dev": false} {
		if got := (Options{Build: buildinfo.Parse(stamp)}).isCLIOf(versionOf(t, "v0.2.0")); got != want {
			t.Errorf("%s: %v, want %v", stamp, got, want)
		}
	}
}

func TestTheReleaseAStepComesFromIsTheLastOneTaken(t *testing.T) {
	t.Parallel()
	st := &state{From: "v0.1.0"}
	if env := (Options{}).env(st, "v0.2.0"); env.From != "v0.1.0" || env.Version != "v0.2.0" {
		t.Errorf("the first version: %+v", env)
	}
	st.Taken = []string{"v0.2.0", "v0.3.0"}
	if env := (Options{}).env(st, "v0.4.0"); env.From != "v0.3.0" {
		t.Errorf("a later version comes from %s, want v0.3.0", env.From)
	}
}
