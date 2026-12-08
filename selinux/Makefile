# The autark8s SELinux policy modules: build them, report what they change, check their rules.
# GNU make, run from this folder. Each target runs in the distribution's build-tools image
# (images/<DIST>-build-tools), against the release that image pins.
#
#   make [DIST=alma|fedora]        build every module (<module>.te) into build/<dist><release>/
#   make diff [DIST=alma|fedora]   load them into a copy of the release's policy store and
#                                  write sediff's report of what they add: sediff.txt
#   make check [DIST=alma|fedora]  load them with the fixtures in test/ into another copy, and check
#                                  each <module>.checks with sesearch
#   make clean                     remove build/
#
# DIST defaults to alma.

DIST ?= alma
SHELL := bash
.SHELLFLAGS := -euo pipefail -c
.DELETE_ON_ERROR:
MODULES := $(basename $(wildcard *.te))

ifeq ($(AUTARK8S_BUILD_TOOLS),)

.DEFAULT_GOAL := all
.PHONY: all diff check
all diff check:
	../images/$(DIST)-build-tools/run make -C selinux AUTARK8S_BUILD_TOOLS=1 DIST=$(DIST) $@

else

# The release, from the image: alma10.3, fedora45.
RELEASE := $(DIST)$(shell . /etc/os-release && echo "$$VERSION_ID")
OUT := build/$(RELEASE)
DEVEL := /usr/share/selinux/devel/Makefile
POLICY_NAME := targeted
STOCK_FILE := $(firstword $(wildcard /etc/selinux/$(POLICY_NAME)/policy/policy.*))
POLICY_FILE := $(notdir $(STOCK_FILE))
PACKAGES := $(MODULES:%=$(OUT)/%.pp)
FIXTURES := $(notdir $(basename $(wildcard test/*.te)))
FIXTURE_PACKAGES := $(FIXTURES:%=$(OUT)/test/%.pp)

.DEFAULT_GOAL := all
.PHONY: all diff check
all: $(PACKAGES)
diff: $(OUT)/sediff.txt
check: $(OUT)/checked/$(POLICY_FILE)
	./check-rules $< $(wildcard $(MODULES:%=%.checks) $(FIXTURES:%=test/%.checks))

# Every module is built beside every module here: the devel Makefile reads a module's .if only
# when its .te is beside it, and a collector's module calls the base's template.
$(OUT)/%.pp: %.te $(wildcard *.if) $(wildcard *.fc)
	mkdir -p $(OUT)/src
	cp $(wildcard *.te *.if *.fc) $(OUT)/src/
	$(MAKE) -C $(OUT)/src -f $(DEVEL) NAME=$(POLICY_NAME) $*.pp
	mv $(OUT)/src/$*.pp $@

$(OUT)/test/%.pp: test/%.te $(wildcard *.if) $(wildcard test/*.fc)
	mkdir -p $(OUT)/test/src
	cp $(wildcard *.te *.if *.fc test/*.te test/*.fc) $(OUT)/test/src/
	$(MAKE) -C $(OUT)/test/src -f $(DEVEL) NAME=$(POLICY_NAME) $*.pp
	mv $(OUT)/test/src/$*.pp $@

# The release's policy store, copied, then built as it is (without/) and with the modules (with/),
# so both policies come from the same build.
$(OUT)/without/$(POLICY_FILE): $(STOCK_FILE)
	rm -rf $(OUT)/without
	mkdir -p $(OUT)/without/var/lib/selinux $(OUT)/without/etc/selinux
	cp -a /var/lib/selinux/$(POLICY_NAME) $(OUT)/without/var/lib/selinux/
	cp -a /etc/selinux/$(POLICY_NAME) /etc/selinux/config /etc/selinux/semanage.conf $(OUT)/without/etc/selinux/
	semodule -p $(abspath $(OUT)/without) -n -B 2>&1 | { grep -v 'Could not set ownership' || true; }
	cp $(OUT)/without/etc/selinux/$(POLICY_NAME)/policy/$(POLICY_FILE) $@

$(OUT)/with/$(POLICY_FILE): $(OUT)/without/$(POLICY_FILE) $(PACKAGES)
	rm -rf $(OUT)/with
	cp -a $(OUT)/without $(OUT)/with
	semodule -p $(abspath $(OUT)/with) -n $(PACKAGES:%=-i %) 2>&1 | { grep -v 'Could not set ownership' || true; }
	cp $(OUT)/with/etc/selinux/$(POLICY_NAME)/policy/$(POLICY_FILE) $@

$(OUT)/checked/$(POLICY_FILE): $(OUT)/with/$(POLICY_FILE) $(FIXTURE_PACKAGES)
	rm -rf $(OUT)/checked
	cp -a $(OUT)/with $(OUT)/checked
	semodule -p $(abspath $(OUT)/checked) -n $(FIXTURE_PACKAGES:%=-i %) 2>&1 | { grep -v 'Could not set ownership' || true; }
	cp $(OUT)/checked/etc/selinux/$(POLICY_NAME)/policy/$(POLICY_FILE) $@

$(OUT)/sediff.txt: $(OUT)/without/$(POLICY_FILE) $(OUT)/with/$(POLICY_FILE)
	sediff $^ >$@
	sediff --stats $^ | { grep -E '^[A-Z].*\(' | grep -vE '\(0 Added, 0 Removed, 0 Modified\)' || true; }

endif

.PHONY: clean
clean:
	rm -rf build
