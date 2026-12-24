// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	ciRoot     = "tofu/clusters/ci/"
	ciVersions = ciRoot + "versions.tf"
	ciLock     = ciRoot + ".terraform.lock.hcl"
	awsBlock   = "    aws = {\n      source  = \"hashicorp/aws\"\n      version = \"6.74.0\"\n    }\n"
	// newProjectVersions is versions.tf with no provider of dns.tf's.
	newProjectVersions = "terraform {\n  required_providers {\n  }\n}\n"
)

// leftBehind is a file of the update's own test of the same rule.
func leftBehind(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "update", "testdata", "left-behind", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// newProviderProject is the takeover project whose root states aws and azurerm as v0.1 wrote them, with their locks.
func newProviderProject(t *testing.T) syncProject {
	t.Helper()
	p, _ := newTakeoverProject(t)
	p.write(t, ciVersions, strings.Replace(newProjectVersions, "  }\n", leftBehind(t, "providers.txt")+"  }\n", 1))
	p.write(t, ciLock, leftBehind(t, "before.lock.hcl"))
	return p
}

// takenOver fails the test when dns.tf is still there, or versions.tf and the lock are not as given.
func (p syncProject) takenOver(t *testing.T, versions, lock string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(p.root, ciRoot, "dns.tf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dns.tf is still there: %v", err)
	}
	if got := p.read(t, ciVersions); got != versions {
		t.Errorf("versions.tf:\n%s\nwant:\n%s", got, versions)
	}
	if got := p.read(t, ciLock); got != lock {
		t.Errorf("the lock:\n%s\nwant:\n%s", got, lock)
	}
}

func TestSyncTakesOutTheProvidersOnlyDNSTFUsed(t *testing.T) {
	p := newProviderProject(t)
	versions, lock := p.read(t, ciVersions), p.read(t, ciLock)

	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out,
		"  would take aws and azurerm out of "+ciLock+": nothing else uses them\n",
		"  would take aws and azurerm out of "+ciVersions+": nothing else uses them\n")
	if p.read(t, ciVersions) != versions || p.read(t, ciLock) != lock || p.read(t, ciRoot+"dns.tf") != takeoverDNSTF {
		t.Fatal("the dry run changed a file")
	}

	out, err = p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out,
		"took aws and azurerm out of "+ciLock+": commit it\n",
		"took aws and azurerm out of "+ciVersions+": commit it\n",
		"deleted "+ciRoot+"dns.tf: commit its removal\n")
	p.takenOver(t, newProjectVersions, leftBehind(t, "after.lock.hcl"))
}

func TestSyncRemovesDNSTFsDataSourcesFromTheState(t *testing.T) {
	p := newProviderProject(t)
	p.write(t, ciRoot+"dns.tf", takeoverDNSTF+"\ndata \"azurerm_dns_zone\" \"parent\" {\n  name = \"infra.example.com\"\n}\n")
	p.answer(t, "state.json", strings.Replace(takeoverState, `"resources":[`,
		`"resources":[{"mode":"data","type":"azurerm_dns_zone","name":"parent","provider":"provider[\"registry.opentofu.org/hashicorp/azurerm\"]","instances":[{"attributes":{"id":"/zones/infra.example.com"}}]},`, 1))
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "removed data.azurerm_dns_zone.parent from the state\n")
	if got := p.stubbed(t, "removed"); got != "azurerm_dns_zone.ci azurerm_dns_a_record.api data.azurerm_dns_zone.parent\n" {
		t.Errorf("tofu state rm removed %q", got)
	}
	p.takenOver(t, newProjectVersions, leftBehind(t, "after.lock.hcl"))
}

func TestSyncKeepsAProviderTheRootStillUses(t *testing.T) {
	awsOnly := strings.Replace(newProjectVersions, "  }\n", awsBlock+"  }\n", 1)
	before := leftBehind(t, "before.lock.hcl")
	azurerm, talos := strings.Index(before, "provider \"registry.opentofu.org/hashicorp/azurerm\""), strings.Index(before, "provider \"registry.opentofu.org/siderolabs/talos\"")
	awsLock := before[:azurerm] + before[talos:]
	t.Run("another file names it", func(t *testing.T) {
		p := newProviderProject(t)
		p.write(t, ciRoot+"own.tf", "resource \"aws_s3_bucket\" \"own\" {}\n")
		if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		p.takenOver(t, awsOnly, awsLock)
	})
	t.Run("its block was changed", func(t *testing.T) {
		p := newProviderProject(t)
		own := strings.NewReplacer("6.74.0", "6.80.0")
		p.write(t, ciVersions, own.Replace(p.read(t, ciVersions)))
		p.write(t, ciLock, own.Replace(before))
		if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		p.takenOver(t, own.Replace(awsOnly), own.Replace(awsLock))
	})
	t.Run("the root has a module of the adopter's", func(t *testing.T) {
		p := newProviderProject(t)
		p.write(t, ciRoot+"own.tf", "module \"own\" {\n  source = \"./own\"\n}\n")
		versions := p.read(t, ciVersions)
		out, err := p.sync(t, noTerminal(), "--apply")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if strings.Contains(out, "took ") {
			t.Errorf("says it took a provider out:\n%s", out)
		}
		p.takenOver(t, versions, before)
	})
}

// stateWith is takeoverState with one more resource, given as its JSON without braces.
func stateWith(resource string) string {
	return strings.Replace(takeoverState, `"resources":[`, `"resources":[{`+resource+`},`, 1)
}

func TestSyncStopsOnAResourceThatWouldLoseItsProviderWithDNSTF(t *testing.T) {
	const (
		azurermConfig = "\nprovider \"azurerm\" {\n  features {}\n}\n"
		configures    = ", which only " + ciRoot + "dns.tf configures\n"
		names         = ", which no file names once " + ciRoot + "dns.tf is gone\n"
		old           = `"mode":"managed","type":"azurerm_dns_zone","name":"old",`
		ofAzurerm     = `"provider":"provider[\"registry.opentofu.org/hashicorp/azurerm\"]`
		instance      = `"instances":[{"attributes":{"id":"/zones/old"}}]`
	)
	for name, c := range map[string]struct{ dns, own, resource, want string }{
		"a configuration dns.tf declares": {
			azurermConfig, "", old + ofAzurerm + `",` + instance,
			"  azurerm_dns_zone.old needs the provider azurerm" + configures},
		"an aliased configuration": {
			"\nprovider \"azurerm\" {\n  alias = \"dns\"\n  features {}\n}\n", "provider \"azurerm\" {\n  features {}\n}\n",
			old + ofAzurerm + `.dns",` + instance,
			"  azurerm_dns_zone.old needs the provider azurerm.dns" + configures},
		"an aliased configuration with for_each": {
			"\nprovider \"azurerm\" {\n  alias    = \"by\"\n  for_each = toset([\"a\"])\n  features {}\n}\n", "",
			old + `"instances":[{"index_key":"a",` + ofAzurerm + `.by[\"a\"]","attributes":{"id":"/zones/old"}}]`,
			"  azurerm_dns_zone.old needs the provider azurerm.by" + configures},
		"a module's resource, with a provider of another name and source": {
			"\nprovider \"cloud\" {}\n", "terraform {\n  required_providers {\n    cloud = {\n      source = \"example/other\"\n    }\n  }\n}\n",
			`"module":"module.own","mode":"managed","type":"other_zone","name":"old","provider":"provider[\"registry.opentofu.org/example/other\"]",` + instance,
			"  module.own.other_zone.old needs the provider cloud" + configures},
		"a provider only versions.tf names": {
			"", "", `"mode":"managed","type":"aws_route53_record","name":"old","provider":"provider[\"registry.opentofu.org/hashicorp/aws\"]",` + instance,
			"  aws_route53_record.old needs the provider aws" + names},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProviderProject(t)
			dns := takeoverDNSTF + c.dns
			p.write(t, ciRoot+"dns.tf", dns)
			if c.own != "" {
				p.write(t, ciRoot+"own.tf", c.own)
			}
			p.answer(t, "state.json", stateWith(c.resource))
			versions, lock := p.read(t, ciVersions), p.read(t, ciLock)
			for _, args := range [][]string{nil, {"--apply"}} {
				out, err := p.sync(t, noTerminal(), args...)
				if err == nil {
					t.Fatalf("%v: the takeover went on:\n%s", args, out)
				}
				contains(t, err.Error(), c.want, "`autark8s cluster tofu ci -- state rm <address>`", "then run sync again")
				if strings.Contains(out, "would take ci off") || strings.Contains(out, "dns: done") {
					t.Errorf("%v: it stopped too late:\n%s", args, out)
				}
				if p.stubbed(t, "removed") != "" || p.read(t, ciVersions) != versions || p.read(t, ciLock) != lock || p.read(t, ciRoot+"dns.tf") != dns {
					t.Errorf("%v: the stopped run changed something", args)
				}
			}
		})
	}
}

func TestSyncTakesOverPastWhatStillHasItsProvider(t *testing.T) {
	const azurerm = `"provider":"provider[\"registry.opentofu.org/hashicorp/azurerm\"]`
	for name, c := range map[string]struct{ dns, own, resource string }{
		"a data source, which a plan drops without its provider": {
			"\nprovider \"azurerm\" {\n  features {}\n}\n", "",
			`"mode":"data","type":"azurerm_dns_zone","name":"old",` + azurerm + `","instances":[{"attributes":{"id":"/zones/old"}}]`},
		"a resource whose configuration is in another file": {
			"\nprovider \"azurerm\" {\n  alias = \"dns\"\n  features {}\n}\n", "provider \"azurerm\" {\n  features {}\n}\n",
			`"mode":"managed","type":"azurerm_dns_zone","name":"old",` + azurerm + `","instances":[{"attributes":{"id":"/zones/old"}}]`},
		"a resource whose module configures its provider": {
			"\nprovider \"azurerm\" {\n  features {}\n}\n", "module \"own\" {\n  source = \"./own\"\n}\n",
			`"module":"module.own","mode":"managed","type":"azurerm_dns_zone","name":"old","provider":"module.own.provider[\"registry.opentofu.org/hashicorp/azurerm\"]","instances":[{"attributes":{"id":"/zones/old"}}]`},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProviderProject(t)
			p.write(t, ciRoot+"dns.tf", takeoverDNSTF+c.dns)
			if c.own != "" {
				p.write(t, ciRoot+"own.tf", c.own)
			}
			p.answer(t, "state.json", stateWith(c.resource))
			if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := p.stubbed(t, "removed"); got != "azurerm_dns_zone.ci azurerm_dns_a_record.api\n" {
				t.Errorf("tofu state rm removed %q", got)
			}
			if _, err := os.Stat(filepath.Join(p.root, ciRoot, "dns.tf")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("dns.tf is still there: %v", err)
			}
		})
	}
}

func TestSyncFinishesATakeoverCutWhileItTakesOutTheProviders(t *testing.T) {
	const relocked = "provider \"registry.opentofu.org/hashicorp/azurerm\" {\n  version = \"9.0.0\"\n}\n\n"
	after := leftBehind(t, "after.lock.hcl")
	for name, left := range map[string]struct{ versions, lock string }{
		"before the lock": {"", ""},
		"after the lock":  {"", after},
		"after versions.tf, and the next init locked the newest version of the provider dns.tf implies": {
			newProjectVersions, strings.Replace(after, "provider ", relocked+"provider ", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProviderProject(t)
			p.answer(t, "state.json", `{"version":4,"resources":[]}`)
			if left.versions != "" {
				p.write(t, ciVersions, left.versions)
			}
			if left.lock != "" {
				p.write(t, ciLock, left.lock)
			}
			if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			p.takenOver(t, newProjectVersions, after)
		})
	}
}

func TestSyncKeepsDNSTFWhenItCantTakeOutAProvider(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes in a read-only folder")
	}
	p := newProviderProject(t)
	dir := filepath.Join(p.root, ciRoot)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	_, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.Contains(err.Error(), "the state no longer holds "+ciRoot+"dns.tf's resources: run sync again") {
		t.Fatalf("got %v", err)
	}
	if p.read(t, ciRoot+"dns.tf") != takeoverDNSTF {
		t.Fatal("dns.tf changed")
	}
}

func TestSyncLeavesTheProvidersOfAClusterItDoesNotTakeOver(t *testing.T) {
	p := newProviderProject(t)
	p.write(t, "autark8s.yaml", strings.Replace(dnsProject, "infra: { zone: infra.example.com, provider: main }", "infra: { zone: infra.example.com }", 1))
	versions, lock := p.read(t, ciVersions), p.read(t, ciLock)
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if p.read(t, ciVersions) != versions || p.read(t, ciLock) != lock {
		t.Error("a provider is gone")
	}
}
