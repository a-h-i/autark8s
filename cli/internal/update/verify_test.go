// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

// signed is a release.Verifier: the digests of the artifacts whose signature verifies, by <artifact>:<version>, and the versions whose CLI and tools do.
type signed struct {
	digests map[string]string
	cli     map[string]bool
	tools   map[string]bool
}

var errUnsigned = errors.New("no valid signature")

func (s signed) Artifact(artifact, version string) (string, error) {
	if d, ok := s.digests[artifact+":"+version]; ok {
		return d, nil
	}
	return "", errUnsigned
}

func (s signed) CLI(version string, run func(string) error) error {
	if !s.cli[version] {
		return errUnsigned
	}
	return run("/verified/autark8s")
}

func (s signed) Tools(version string) error {
	if !s.tools[version] {
		return errUnsigned
	}
	return nil
}

// mirrored gives the digest of each <artifact>:<version> a mirror has, by the scheme it is read with.
type mirrored map[string]string

func (m mirrored) Digest(artifact, tag string, insecure bool) (string, error) {
	if d, ok := m[fmt.Sprintf("%s:%s insecure=%v", artifact, tag, insecure)]; ok {
		return d, nil
	}
	return "", errors.New("not found")
}

func TestNoVersionIsTakenBeforeAllOfThemAreVerified(t *testing.T) {
	t.Parallel()
	const mirror, modules = "oci://registry.example.com/kubernetes", "oci://registry.example.com/tofu"
	all := func() (signed, mirrored) {
		return signed{digests: map[string]string{
				release.PlatformArtifact + ":v0.1.0": "sha256:p1", release.PlatformArtifact + ":v0.2.0": "sha256:p2",
				release.ModuleArtifact + ":v0.1.0": "sha256:m1", release.ModuleArtifact + ":v0.2.0": "sha256:m2"},
				tools: map[string]bool{"v0.1.0": true}},
			mirrored{mirror + ":v0.1.0 insecure=true": "sha256:p1", mirror + ":v0.2.0 insecure=true": "sha256:p2",
				modules + ":v0.1.0 insecure=false": "sha256:m1", modules + ":v0.2.0 insecure=false": "sha256:m2"}
	}
	tag := pin{file: "kubernetes/a/a.autark8s.yaml", artifact: mirror, upstream: release.PlatformArtifact, insecure: true}
	digest := tag
	digest.digest = true
	module := pin{file: "tofu/clusters/a/main.tf", artifact: modules, upstream: release.ModuleArtifact}
	official := pin{file: "kubernetes/b/b.autark8s.yaml", artifact: release.PlatformArtifact, upstream: release.PlatformArtifact}
	for name, c := range map[string]struct {
		change func(signed, mirrored)
		last   string
		want   string
	}{
		"all signed": {func(signed, mirrored) {}, "v0.2.0", ""},
		"the platform is not": {func(s signed, _ mirrored) { delete(s.digests, release.PlatformArtifact+":v0.2.0") }, "v0.2.0",
			"v0.2.0: the platform's artifact is not verified: no valid signature"},
		"the modules are not": {func(s signed, _ mirrored) { delete(s.digests, release.ModuleArtifact+":v0.1.0") }, "v0.2.0",
			"v0.1.0: the platform's OpenTofu modules is not verified: no valid signature"},
		"the tools of a release with an archive": {func(s signed, _ mirrored) { delete(s.tools, "v0.1.0") }, "v0.1.0",
			"v0.1.0: autark8s-tools is not verified: no valid signature"},
		"a mirror without the release": {func(_ signed, m mirrored) { delete(m, mirror+":v0.2.0 insecure=true") }, "v0.2.0",
			"v0.2.0: kubernetes/a/a.autark8s.yaml: cannot read the mirror's digest: not found"},
		"a mirror with something else": {func(_ signed, m mirrored) { m[modules+":v0.1.0 insecure=false"] = "sha256:evil" }, "v0.2.0",
			"v0.1.0: tofu/clusters/a/main.tf: the mirror " + modules + " names sha256:evil, not sha256:m1, the digest verified on " + release.ModuleArtifact},
	} {
		verifier, digests := all()
		c.change(verifier, digests)
		o := Options{Verify: verifier, Digests: digests, Snapshots: Snapshots{"v0.2.0": {EmbeddedTools: true}}}
		got, mirrors, err := o.verify(c.last, []string{"v0.1.0", "v0.2.0"}, &pinSet{pins: []pin{tag, digest, module, official}})
		says(t, name, "", err, c.want)
		if c.want != "" {
			continue
		}
		if want := (verified{map[string]string{"v0.1.0": "sha256:p1", "v0.2.0": "sha256:p2"}, map[string]string{"v0.1.0": "sha256:m1", "v0.2.0": "sha256:m2"}}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
		refs := mirrorRefs(mirrors)
		if want := []mirrorRef{{tag.file, mirror}, {module.file, modules}}; !slices.Equal(refs, want) {
			t.Errorf("%s: the mirrors are %v, want %v", name, refs, want)
		}
		var out strings.Builder
		warnUnverified(&out, refs)
		if want := "warning: cluster a takes the platform from " + mirror + ", a mirror; its Flux deploys each release unverified\n" +
			"warning: cluster a takes the platform's OpenTofu modules from " + modules + ", a mirror, by tag; OpenTofu fetches each release unverified\n"; out.String() != want {
			t.Errorf("%s: printed\n%swant\n%s", name, out.String(), want)
		}
	}
}

func TestOnlyAVerifiedDigestIsGiven(t *testing.T) {
	t.Parallel()
	v := verified{Platform: map[string]string{"v0.2.0": "sha256:p"}, Modules: map[string]string{"v0.2.0": "sha256:m"}}
	for artifact, want := range map[string]string{release.PlatformArtifact: "sha256:p", release.ModuleArtifact: "sha256:m"} {
		if got, err := v.Digest(artifact, "v0.2.0", false); err != nil || got != want {
			t.Errorf("%s: %s, %v, want %s", artifact, got, err, want)
		}
		_, err := v.Digest(artifact, "v0.3.0", false)
		says(t, artifact, "", err, artifact+":v0.3.0 was not verified")
	}
	_, err := v.Digest("oci://registry.example.com/kubernetes", "v0.2.0", false)
	says(t, "a mirror", "", err, "oci://registry.example.com/kubernetes is not an artifact on ghcr.io that update verifies")
}

func TestAModuleDigestMustBeTheOneOfThePinnedRelease(t *testing.T) {
	t.Parallel()
	source := func(digest string) string { return release.ModuleArtifact + "//cluster?digest=" + digest }
	pinned := func(digests ...string) *pinSet {
		s := &pinSet{files: map[string][]byte{}}
		for i, d := range digests {
			file := fmt.Sprintf("tofu/clusters/%c/main.tf", 'a'+i)
			s.files[file] = []byte(source(d))
			s.add(pin{file: file, name: "source", upstream: release.ModuleArtifact, digest: true, end: len(source(d))})
		}
		return s
	}
	verifier := signed{digests: map[string]string{release.ModuleArtifact + ":v0.1.0": "sha256:m1"}}
	says(t, "the release's", "", pinned("sha256:m1", "sha256:m1").checkModuleDigests("v0.1.0", verifier), "")
	says(t, "another", "", pinned("sha256:m1", "sha256:old").checkModuleDigests("v0.1.0", verifier),
		"the module sources name a digest that is not sha256:m1, the modules of v0.1.0, which the project pins; make them name it, then run update again:\n  tofu/clusters/b/main.tf: source: sha256:old")
	says(t, "an unsigned release", "", pinned("sha256:m1").checkModuleDigests("v0.2.0", verifier),
		"v0.2.0: the platform's OpenTofu modules, which the project pins by digest, are not verified: no valid signature")
	says(t, "no module by digest", "", pinned().checkModuleDigests("v0.2.0", verifier), "")
}

func TestOnlyAVerifiedCLIIsHandedTheUpdate(t *testing.T) {
	t.Parallel()
	failed := errors.New("exit status 3")
	for name, c := range map[string]struct {
		build, startedBy string
		verified         bool
		result           error
		want             string
		ran              string
	}{
		"verified":                {build: "v0.1.0", verified: true, ran: "AUTARK8S_UPDATE_TARGET_RUN=v0.1.0 /verified/autark8s update --continue --yes"},
		"from a build of its own": {build: "dev", verified: true, ran: "AUTARK8S_UPDATE_TARGET_RUN=dev /verified/autark8s update --continue --yes"},
		"its failure":             {build: "v0.1.0", verified: true, result: failed, want: "exit status 3", ran: "AUTARK8S_UPDATE_TARGET_RUN=v0.1.0 /verified/autark8s update --continue --yes"},
		"interrupted":             {build: "v0.1.0", verified: true, result: context.Canceled, want: "context canceled before the CLI of v0.2.0 ran", ran: "AUTARK8S_UPDATE_TARGET_RUN=v0.1.0 /verified/autark8s update --continue --yes"},
		"not verified":            {build: "v0.1.0", want: "v0.2.0: the CLI is not verified, so it does not run: no valid signature"},
		"handed off already":      {build: "v0.1.1", startedBy: "v0.1.0", verified: true, want: "started as the CLI of v0.2.0, but this is v0.1.1; a run does not start another"},
	} {
		ran := ""
		o := Options{Apply: true, Build: buildinfo.Parse(c.build), StartedBy: c.startedBy, Out: &strings.Builder{}, Verify: signed{cli: map[string]bool{"v0.2.0": c.verified}},
			Handoff: func(_ string, env []string, name string, args ...string) error {
				ran = strings.Join(slices.Concat(env, []string{name}, args), " ")
				return c.result
			}}
		says(t, name, "", o.handOff("v0.2.0", o.targetArgs("--continue")), c.want)
		if ran != c.ran {
			t.Errorf("%s: ran %q, want %q", name, ran, c.ran)
		}
	}
}

func TestTheTargetsCLIIsToldToInstallOnlyWhereItWould(t *testing.T) {
	t.Parallel()
	for want, args := range map[string][]string{
		"update --to v0.2.0 --yes": Options{Apply: true}.targetArgs("--to", "v0.2.0"),
		"update --to v0.2.0":       Options{}.targetArgs("--to", "v0.2.0"),
		"update --abort":           Options{Apply: true}.targetArgs("--abort"),
	} {
		if got := strings.Join(args, " "); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	// The release the operator ran, however often the update was handed off.
	if got := (Options{Build: buildinfo.Parse("v0.2.0"), StartedBy: "v0.1.0"}).startedBy(); got != "v0.1.0" {
		t.Errorf("started by %s, want v0.1.0", got)
	}
}

func TestTheDependenciesAreInstalledOnlyWithAYes(t *testing.T) {
	t.Parallel()
	const installed = "mise install, mise run ansible-deps"
	noTerminal, failed := errors.New("no terminal"), errors.New("exit status 1")
	for name, c := range map[string]struct {
		apply, yes bool
		asked, run error
		want       string
		ran        string
	}{
		"yes":           {yes: true, ran: installed},
		"no":            {},
		"not asked":     {apply: true, asked: noTerminal, ran: installed},
		"cannot ask":    {asked: noTerminal, want: "no terminal"},
		"install fails": {yes: true, run: failed, want: "mise install: exit status 1", ran: "mise install"},
	} {
		var ran []string
		var out strings.Builder
		o := Options{Apply: c.apply, Out: &out, Confirm: func(string) (bool, error) { return c.yes, c.asked },
			Run: func(_, name string, args ...string) error {
				ran = append(ran, strings.Join(append([]string{name}, args...), " "))
				return c.run
			}}
		says(t, name, "", o.install(), c.want)
		if got := strings.Join(ran, ", "); got != c.ran {
			t.Errorf("%s: ran %q, want %q", name, got, c.ran)
		}
		if told := out.String() == "\nnot installed; run them yourself:\n  mise install\n  mise run ansible-deps\n"; told != (name == "no") {
			t.Errorf("%s: printed %q", name, out.String())
		}
	}
}
