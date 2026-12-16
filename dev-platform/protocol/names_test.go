// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"strings"
	"testing"
)

func TestALinksAliasReadsBackAsItsOwner(t *testing.T) {
	for _, owner := range []LinkOwner{{UID: 0, Namespace: "a", NetNS: 1}, {UID: 4294967295, Namespace: strings.Repeat("x", 63), NetNS: 1<<64 - 1}} {
		if got, marked := ParseLinkAlias(owner.Alias()); !marked || got != owner {
			t.Errorf("ParseLinkAlias(%q) = %+v, %v", owner.Alias(), got, marked)
		}
		if len(owner.Alias()) > 255 {
			t.Errorf("the kernel takes no alias of %d bytes", len(owner.Alias()))
		}
	}
	for _, alias := range []string{"", "autark8s-dev link uid=01000 namespace=dev netns=1", "autark8s-dev link uid=1000 namespace=dev netns=1 ",
		"autark8s-dev link uid=1000 namespace=dev netns=1\n", "autark8s-dev link uid=1000 namespace= netns=1",
		"autark8s-dev link uid=4294967296 namespace=dev netns=1", "autark8s-dev network uid=1000"} {
		if owner, marked := ParseLinkAlias(alias); marked {
			t.Errorf("ParseLinkAlias(%q) reads %+v", alias, owner)
		}
	}
}

func TestASuffixIsOneUsersAndOneNamespaces(t *testing.T) {
	if got := NamespaceSuffix("dev", 1000); got != "dev.u1000.autark8s.internal" {
		t.Errorf("NamespaceSuffix = %q", got)
	}
	for _, uid := range []uint32{1000, 4294967295} {
		if got := NamespaceSuffix("dev", uid); !strings.HasSuffix(got, "."+UserSuffix(uid)) || strings.HasSuffix(got, "."+UserSuffix(uid-1)) {
			t.Errorf("the suffix of uid %d's namespace is %q", uid, got)
		}
	}
	for _, label := range []string{"a", "0", "a-b", strings.Repeat("a", 63)} {
		if !IsLabel(label) {
			t.Errorf("%q is not a label", label)
		}
	}
	for _, text := range []string{"", "a.b", ".", "a.", "A", "-a", "a-", "a_b", "a\n", "\na", "a b", "*", strings.Repeat("a", 64)} {
		if IsLabel(text) {
			t.Errorf("%q is a label", text)
		}
	}
}
