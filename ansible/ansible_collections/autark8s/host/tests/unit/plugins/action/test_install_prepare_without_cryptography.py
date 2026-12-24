# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit test of the install's preparation on a workstation whose Python has no cryptography."""

import importlib
import sys

import pytest

PLUGINS = "ansible_collections.autark8s.host.plugins"
SUMS = {"vmlinuz": "a" * 64, "initrd": "b" * 64}


@pytest.fixture
def preparation_without_cryptography(monkeypatch):
    """The preparation's module, imported again while every import of cryptography fails."""
    for name in list(sys.modules):
        if name.split(".")[0] == "cryptography" or name.startswith(f"{PLUGINS}.plugin_utils"):
            monkeypatch.delitem(sys.modules, name)
    monkeypatch.setitem(sys.modules, "cryptography", None)
    return importlib.import_module(f"{PLUGINS}.plugin_utils.install_prepare")


def test_the_preparation_says_cryptography_is_missing_and_sends_nothing(preparation_without_cryptography):
    sent = []
    with pytest.raises(RuntimeError) as refused:
        preparation_without_cryptography.prepare(
            ["ssh", "host"], "@INSTALLER_HOST_KEY@\n", "true", "https://tree.example", SUMS, "x", sent.append
        )
    assert str(refused.value) == (
        "Failed to import the required Python library (cryptography) on the workstation's Python "
        f"{sys.executable}. Install it for the Python that runs ansible-core."
    )
    assert sent == []
