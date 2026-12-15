# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the install_treeinfo filter: the installer's checksums from a tree's .treeinfo."""

from ansible_collections.autark8s.host.plugins.filter.install_treeinfo import install_treeinfo

KERNEL, INITRD = "a" * 64, "b" * 64
TREEINFO = f"""[general]
arch = x86_64

[checksums]
images/efiboot.img = sha256:{"c" * 64}
images/pxeboot/initrd.img = sha256:{INITRD}
images/pxeboot/vmlinuz = sha256:{KERNEL}
"""


def test_the_kernels_and_the_initrds_sums_are_read():
    assert install_treeinfo(TREEINFO) == {"vmlinuz": KERNEL, "initrd": INITRD, "errors": []}


def test_each_missing_sum_is_named_by_its_path():
    text = TREEINFO.replace(f"images/pxeboot/initrd.img = sha256:{INITRD}\n", "")
    assert install_treeinfo(text) == {"vmlinuz": KERNEL, "initrd": None, "errors": ["images/pxeboot/initrd.img"]}
    assert install_treeinfo("")["errors"] == ["images/pxeboot/vmlinuz", "images/pxeboot/initrd.img"]


def test_a_sum_that_is_not_a_sha256_is_missing():
    text = f"images/pxeboot/vmlinuz = sha256:{KERNEL[:-1]}\nimages/pxeboot/initrd.img = md5:{INITRD}\n"
    assert install_treeinfo(text)["errors"] == ["images/pxeboot/vmlinuz", "images/pxeboot/initrd.img"]


def test_a_sum_that_a_tree_lists_twice_is_missing():
    text = TREEINFO + f"images/pxeboot/vmlinuz = sha256:{'d' * 64}\n"
    assert install_treeinfo(text) == {"vmlinuz": None, "initrd": INITRD, "errors": ["images/pxeboot/vmlinuz"]}


def test_nothing_is_an_error_for_the_filter_to_raise():
    assert install_treeinfo(None)["errors"] == ["images/pxeboot/vmlinuz", "images/pxeboot/initrd.img"]
