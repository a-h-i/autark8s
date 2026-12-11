# The autark8s SELinux policy modules: build them, report what they change, check their rules.
# GNU make, run from this folder. Each target runs in the distribution's build-tools image
# (images/<DIST>-build-tools), against the release that image pins.
#
#   make [DIST=alma|fedora]        build every module (<module>.te) into build/<dist><release>/
#   make diff [DIST=alma|fedora]   load them into a copy of the release's policy store and write
#                                  sediff.txt: what differs from the release's policy as shipped
#   make check [DIST=alma|fedora]  load them into a copy of the release's policy store, and check
#                                  that it grants what each <module>.checks lists (check-rules)
#   make rpm [DIST=alma|fedora]    build the packages from autark8s-selinux.spec and from each
#                                  ../packaging/*.spec, and rpmlint them; an exporter's spec
#                                  downloads upstream's release and checks its sha256
#   make test-rpm [DIST=alma|fedora]  install, upgrade and erase the policy's packages in the image, as
#                                  root (test-rpm), and check that what autark8s-host requires can be
#                                  installed (../packaging/test-host-rpm)
#   make clean                     remove build/
#
# DIST defaults to alma.

DIST ?= alma
SHELL := bash
.SHELLFLAGS := -euo pipefail -c
.DELETE_ON_ERROR:
MODULES := $(basename $(wildcard *.te))
# Modules in CIL, such as a collector's port label.
CIL_MODULES := $(wildcard *.cil)

ifeq ($(AUTARK8S_BUILD_TOOLS),)

.DEFAULT_GOAL := all
.PHONY: all diff check rpm
all diff check rpm:
	../images/$(DIST)-build-tools/run make -C selinux AUTARK8S_BUILD_TOOLS=1 DIST=$(DIST) $@

.PHONY: test-rpm
test-rpm:
	../images/$(DIST)-build-tools/run make -C selinux AUTARK8S_BUILD_TOOLS=1 DIST=$(DIST) rpm rpm-next
	../images/$(DIST)-build-tools/run --root selinux/test-rpm $(DIST)
	../images/$(DIST)-build-tools/run --root packaging/test-host-rpm $(DIST)

else

# The release, from the image: alma10.3, fedora45.
RELEASE := $(DIST)$(shell . /etc/os-release && echo "$$VERSION_ID")
OUT := build/$(RELEASE)
DEVEL := /usr/share/selinux/devel/Makefile
POLICY_NAME := targeted
STOCK_FILE := $(firstword $(wildcard /etc/selinux/$(POLICY_NAME)/policy/policy.*))
POLICY_FILE := $(notdir $(STOCK_FILE))
PACKAGES := $(MODULES:%=$(OUT)/%.pp)

.DEFAULT_GOAL := all
.PHONY: all diff check rpm rpm-next
all: $(PACKAGES)
diff: $(OUT)/sediff.txt
check: $(OUT)/with/$(POLICY_FILE)
	./check-rules $< $(wildcard $(MODULES:%=%.checks))

# Every module is built beside every module here: the devel Makefile reads a module's .if only
# when its .te is beside it, and a collector's module calls the base's template.
$(OUT)/%.pp: %.te $(wildcard *.if) $(wildcard *.fc)
	mkdir -p $(OUT)/src
	cp $(wildcard *.te *.if *.fc) $(OUT)/src/
	$(MAKE) -C $(OUT)/src -f $(DEVEL) NAME=$(POLICY_NAME) $*.pp
	mv $(OUT)/src/$*.pp $@

# A copy of the release's policy store with the modules installed. The diff is against the
# release's policy as shipped, so anything else that differs shows too.
$(OUT)/with/$(POLICY_FILE): $(STOCK_FILE) $(PACKAGES) $(CIL_MODULES)
	rm -rf $(OUT)/with
	mkdir -p $(OUT)/with/var/lib/selinux $(OUT)/with/etc/selinux
	cp -a /var/lib/selinux/$(POLICY_NAME) $(OUT)/with/var/lib/selinux/
	cp -a /etc/selinux/$(POLICY_NAME) /etc/selinux/config /etc/selinux/semanage.conf $(OUT)/with/etc/selinux/
	semodule -p $(abspath $(OUT)/with) -n $(PACKAGES:%=-i %) $(CIL_MODULES:%=-i %) 2>&1 | { grep -v 'Could not set ownership' || true; }
	cp $(OUT)/with/etc/selinux/$(POLICY_NAME)/policy/$(POLICY_FILE) $@

$(OUT)/sediff.txt: $(STOCK_FILE) $(OUT)/with/$(POLICY_FILE)
	sediff $^ >$@
	sediff --stats $^ | { grep -E '^[A-Z].*\(' | grep -vE '\(0 Added, 0 Removed, 0 Modified\)' || true; }

# The packages, built from each spec; the policy's sources are gathered in one folder, as rpmbuild wants.
rpm:
	rm -rf $(OUT)/rpm
	mkdir -p $(OUT)/rpm/SOURCES
	cp ../LICENSE $(wildcard *.te *.if *.fc *.cil) $(OUT)/rpm/SOURCES/
	rpmbuild -bb --define '_topdir $(abspath $(OUT)/rpm)' autark8s-selinux.spec
	for spec in ../packaging/*.spec; do \
		rpmbuild -bb --undefine _disable_source_fetch --define '_topdir $(abspath $(OUT)/rpm)' "$$spec"; \
	done
	rpmlint --rpmlintrc ../packaging/rpmlintrc autark8s-selinux.spec ../packaging/*.spec $(OUT)/rpm/RPMS/*/*.rpm

# The policy's packages one Release on, for test-rpm to upgrade to.
rpm-next:
	rm -rf $(OUT)/rpm-next
	mkdir -p $(OUT)/rpm-next/SOURCES
	cp ../LICENSE $(wildcard *.te *.if *.fc *.cil) $(OUT)/rpm-next/SOURCES/
	awk '/^Release:/ { sub(/[0-9]+/, $$2 + 1) } 1' autark8s-selinux.spec >$(OUT)/rpm-next/next.spec
	rpmbuild -bb --define '_topdir $(abspath $(OUT)/rpm-next)' $(OUT)/rpm-next/next.spec >/dev/null

endif

.PHONY: clean
clean:
	rm -rf build
