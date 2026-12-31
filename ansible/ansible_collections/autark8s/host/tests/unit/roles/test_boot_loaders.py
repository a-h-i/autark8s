# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the check of the boot loaders and of their repair, run together on a host whose drives are files."""

import hashlib
import importlib.util
import json
import pathlib
import subprocess

import pytest

FILES = pathlib.Path(__file__).parents[3] / "roles/boot_loaders/files"
BIOS_BOOT = "21686148-6449-6e6f-744e-656564454649"
START = 34


def load(name):
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), FILES / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class Host:
    """A mirror of two drives, the installed packages, and the tools that the two programs call."""

    def __init__(self, folder, monkeypatch):
        self.package, self.boot, self.efi = folder / "package", folder / "boot/grub2/i386-pc", folder / "efi"
        self.by_id, self.dev = folder / "by-id", folder / "dev"
        for path in (self.package, self.boot, self.efi, self.by_id, self.dev):
            path.mkdir(parents=True)
        self.starts = {}
        self.not_under_boot = set()
        self.fails = set()
        self.unlisted, self.untyped = set(), set()
        self.images_made = 0
        self.read_only = set()
        self.cut_off_after = None
        self.wrote = []
        self.check, self.repair = load("boot-loaders-check"), load("boot-loaders-repair")
        monkeypatch.setattr(self.check, "BY_ID", f"{self.by_id}/")
        monkeypatch.setattr(self.check, "EFI", f"{self.efi}/")
        monkeypatch.setattr(self.check, "PACKAGE", str(self.package))
        monkeypatch.setattr(self.check, "INSTALLED", str(self.boot))
        monkeypatch.setattr(self.check, "call", self.call)
        monkeypatch.setattr(self.repair, "check", lambda: json.loads(json.dumps(self.check.report())))
        monkeypatch.setattr(self.repair, "grub_install", self.grub_install)
        self.efi_files = {"shimx64.efi": b"shim 1", "grubx64.efi": b"grub 1"}
        for name, data in self.efi_files.items():
            (self.efi / name).write_bytes(data)
        self.update(kernel=b"kernel 1", module=b"module 1", boot=b"boot 1")
        for name in ("a", "b"):
            self.drive(name)
            assert self.grub_install(self.device(name))
        self.wrote.clear()

    def update(self, **files):
        """What an update of the package brings: any of its kernel image, a module and its boot code."""
        names = {"kernel": "kernel.img", "module": "normal.mod", "boot": "boot.img"}
        for key, data in files.items():
            if key == "boot":
                data = b"\xeb\x63\x90" + bytes(100) + b"GRUB " + data.ljust(404, b"\0")
            (self.package / names[key]).write_bytes(data)

    def device(self, name):
        return str(self.dev / name)

    def drive(self, name, start=START):
        pathlib.Path(self.device(name)).write_bytes(bytes(1 << 17))
        (self.by_id / f"ata-{name}").symlink_to(self.device(name))
        self.starts[self.device(name)] = start

    def core(self, prefix, modules):
        return b"".join(
            [(self.package / "kernel.img").read_bytes(), prefix.encode(), *(m.encode() for m in modules)]
        ).ljust(1500, b"c")

    def call(self, *argv):
        if argv[0] in self.fails:
            raise subprocess.CalledProcessError(1, argv, stderr=f"{argv[0]}: it broke\n")
        match argv:
            case ["findmnt", *_]:
                return "/dev/md127\n"
            case ["lsblk", "-snrpo", *_]:
                return "/dev/md127 raid1\n" + "".join(
                    f"{device}2 part\n{device} disk\n" for device in self.starts if device not in self.not_under_boot
                )
            case ["lsblk", "-nrpo", _, device] if device in self.unlisted:
                raise subprocess.CalledProcessError(32, argv, stderr=f"lsblk: {device}: not a block device\n")
            case ["lsblk", "-nrpo", _, device] if device in self.untyped:
                return f"{device}  \n{device}1  2048\n{device}4  34\n"
            case ["lsblk", "-nrpo", _, device]:
                start = self.starts[device]
                return f"{device}  \n{device}1 c12a7328-f81f-11d2-ba4b-00a0c93ec93b 2048\n" + (
                    f"{device}4 {BIOS_BOOT} {start}\n" if start else ""
                )
            case ["grub2-probe", "--target", target, _]:
                answers = {
                    "drive": "(mduuid/1)",
                    "fs": "ext2",
                    "partmap": "gpt\ngpt",
                    "abstraction": "diskfilter\nmdraid1x",
                }
                return answers[target] + "\n"
            case ["grub2-mkrelpath", _]:
                return "/grub2\n"
            case ["grub2-mkimage", "-d", _, "-p", prefix, "-o", image, "-O", "i386-pc", "-C", "auto", *modules]:
                self.images_made += 1
                pathlib.Path(image).write_bytes(self.core(prefix, modules))
                return ""
            case ["rpm", *_]:
                rows = [
                    f"{self.efi}/{name}|{hashlib.sha256(data).hexdigest()}|" for name, data in self.efi_files.items()
                ]
                return "\n".join([*rows, f"{self.efi}/grub.cfg||cng", "/usr/share/doc/shim|abc|d"]) + "\n"
        raise AssertionError(f"no such command: {argv}")

    def grub_install(self, *argv):
        """As the real one: it writes /boot and the drive, and leaves both as they were when it can't write the drive."""
        *options, device = argv
        if self.cut_off_after == len(self.wrote):
            raise KeyboardInterrupt
        if options != ["--no-bootsector"]:
            if device in self.read_only or self.starts[device] is None:
                return False
            self.write_drive(device)
        self.wrote.append((*options, pathlib.Path(device).name))
        for name in ("normal.mod", "boot.img"):
            (self.boot / name).write_bytes((self.package / name).read_bytes())
        return True

    def write_drive(self, device):
        start = self.starts[device]
        core = bytearray(self.core("(mduuid/1)/grub2", ["ext2", "part_gpt", "diskfilter", "mdraid1x", "biosdisk"]))
        core[500:508], core[508:510], core[528:530] = (start + 1).to_bytes(8, "little"), b"\x05\x00", b"\x07\x01"
        code = bytearray((self.package / "boot.img").read_bytes())
        code[92:100], code[440:512] = start.to_bytes(8, "little"), b"partition table".ljust(72, b"\1")
        with open(device, "r+b") as disk:
            disk.write(code)
            disk.seek(start * 512)
            disk.write(core)

    def states(self):
        """The parts that are not current, each as (part, drive, state)."""
        parts = self.check.report()["parts"]
        return [(p["part"], p.get("drive"), p["state"]) for p in parts if p["state"] != "current"]

    def run(self):
        """What a run of the repair wrote, and its exit code."""
        self.wrote.clear()
        code = self.repair.main()
        return list(self.wrote), code


@pytest.fixture
def host(tmp_path, monkeypatch):
    return Host(tmp_path, monkeypatch)


def test_a_host_as_installed_is_healthy_and_nothing_is_written(host):
    report = host.check.report()
    assert (report["healthy"], report["both_loaders"], host.states()) == (True, True, [])
    assert host.run() == ([], 0)


def test_an_update_of_the_core_image_alone_is_written_on_each_drive_once(host):
    host.update(kernel=b"kernel 2")
    assert host.states() == [("bios-core-image", "ata-a", "old"), ("bios-core-image", "ata-b", "old")]
    assert host.run() == ([("a",), ("b",)], 0)
    assert host.run() == ([], 0)


def test_an_update_of_a_module_alone_writes_no_drive(host):
    host.update(module=b"module 2")
    assert host.states() == [("bios-files", None, "old")]
    assert host.run() == ([("--no-bootsector", "a")], 0)


def test_new_boot_code_reaches_a_drive_that_failed_at_the_next_run(host, capsys):
    host.update(boot=b"boot 2")
    host.read_only = {host.device("a")}
    assert host.run() == ([("--no-bootsector", "a"), ("b",)], 1)
    assert capsys.readouterr().err == "still not healthy: bios-boot-code is old: ata-a\n"
    host.read_only = set()
    assert host.run() == ([("a",)], 0)


def test_a_run_cut_off_between_two_drives_is_finished_by_the_next(host):
    host.update(kernel=b"kernel 2", boot=b"boot 2")
    host.cut_off_after = 2
    with pytest.raises(KeyboardInterrupt):
        host.run()
    host.cut_off_after = None
    assert host.states() == [("bios-boot-code", "ata-b", "old"), ("bios-core-image", "ata-b", "old")]
    assert host.run() == ([("b",)], 0)


def test_a_drive_whose_loader_was_wiped_is_missing_it(host):
    pathlib.Path(host.device("b")).write_bytes(bytes(1 << 17))
    assert host.states() == [("bios-boot-code", "ata-b", "missing"), ("bios-core-image", "ata-b", "missing")]
    assert host.run() == ([("b",)], 0)


def test_boot_code_that_names_another_place_is_old(host):
    with open(host.device("a"), "r+b") as disk:
        disk.seek(92)
        disk.write((2048).to_bytes(8, "little"))
    assert host.states() == [("bios-boot-code", "ata-a", "old")]


def test_the_drive_left_in_a_degraded_mirror_is_written(host):
    del host.starts[host.device("a")]
    host.update(kernel=b"kernel 2")
    assert host.run() == ([("b",)], 0)


@pytest.mark.parametrize(
    "damage", [bytes(12), (99).to_bytes(8, "little"), (START + 1).to_bytes(8, "little") + b"\1\0", None]
)
def test_a_core_image_whose_block_list_is_wrong_is_old(host, damage):
    with open(host.device("b"), "r+b") as disk:
        disk.seek(START * 512 + (500 if damage else 510))
        disk.write(damage or b"\0\0")
    assert host.states() == [("bios-core-image", "ata-b", "old")]
    assert host.run() == ([("b",)], 0)


@pytest.mark.parametrize(
    ("fault", "why"),
    [("unlisted", "not a block device"), ("untyped", "lsblk gives a type for none of its partitions")],
)
def test_a_drive_whose_partitions_cannot_be_told_is_named_and_the_other_is_written(host, fault, why, capsys):
    getattr(host, fault).add(host.device("a"))
    host.update(kernel=b"kernel 2")
    assert host.check.report()["both_loaders"] is True
    assert host.run() == ([("b",)], 1)
    err = capsys.readouterr().err
    assert err.startswith("still not healthy: bios-boot-partition is unreadable: ata-a: ") and why in err


def test_a_host_none_of_whose_drives_shows_the_partition_and_one_cannot_be_told(host):
    host.unlisted = {host.device("a")}
    host.starts[host.device("b")] = None
    assert host.check.report()["both_loaders"] is None


def test_the_expected_core_image_is_made_once_for_all_drives(host):
    host.images_made = 0
    host.check.report()
    assert host.images_made == 1


@pytest.mark.parametrize("command", ["findmnt", "lsblk"])
def test_drives_that_cannot_be_found_are_unhealthy(host, command, capsys):
    host.fails = {command}
    report = host.check.report()
    assert (report["healthy"], report["both_loaders"]) == (False, None)
    assert host.run() == ([], 1)
    assert capsys.readouterr().err == f"still not healthy: drives is unreadable: {command}: it broke\n"


def test_no_drive_under_boot_is_unhealthy(host):
    host.starts.clear()
    assert (host.check.report()["both_loaders"], host.states()) == (None, [("drives", None, "unreadable")])


def test_a_drive_without_the_partition_is_named_and_not_written(host, capsys):
    host.starts[host.device("b")] = None
    host.update(kernel=b"kernel 2")
    assert host.run() == ([("a",)], 1)
    assert capsys.readouterr().err == "still not healthy: bios-boot-partition is missing: ata-b\n"


def test_a_drive_that_cannot_be_read_is_named_and_not_written(host, capsys):
    pathlib.Path(host.device("b")).unlink()
    assert host.run() == ([], 1)
    assert "bios-boot-loader is unreadable: ata-b: " in capsys.readouterr().err


@pytest.mark.parametrize("start", [None, 2048])
def test_a_host_from_before_has_one_loader_whatever_its_spare_drive_holds(host, start):
    for name in ("a", "b"):
        host.starts[host.device(name)] = start
    host.drive("spare-of-a-newer-install")
    host.not_under_boot = {host.device("spare-of-a-newer-install")}
    assert host.check.report()["both_loaders"] is False


@pytest.mark.parametrize(("change", "state"), [("unlink", "missing"), ("older", "old")])
def test_a_file_of_uefi_is_reported_and_left_to_the_playbook(host, change, state, capsys):
    file = host.efi / "grubx64.efi"
    file.unlink() if change == "unlink" else file.write_bytes(b"grub 0")
    assert host.states() == [("uefi", None, state)]
    assert host.run() == ([], 1)
    assert capsys.readouterr().err == f"still not healthy: uefi is {state}: {file}\n"


def test_a_file_of_uefi_that_cannot_be_read_is_named(host, capsys):
    file = host.efi / "grubx64.efi"
    file.unlink()
    file.mkdir()
    assert host.states() == [("uefi", None, "unreadable")]
    assert host.run() == ([], 1)
    assert capsys.readouterr().err == f"still not healthy: uefi is unreadable: {file}\n"


def test_the_bios_loader_is_written_when_rpm_cannot_name_the_files_of_uefi(host, capsys):
    host.fails = {"rpm"}
    host.update(kernel=b"kernel 2")
    assert host.run() == ([("a",), ("b",)], 1)
    assert capsys.readouterr().err == "still not healthy: uefi is unreadable: rpm: it broke\n"


def test_a_drive_without_a_name_for_a_host_file_goes_by_the_kernels(host):
    (host.by_id / "ata-a").rename(host.by_id / "wwn-a")
    host.update(kernel=b"kernel 2")
    assert host.states() == [("bios-core-image", host.device("a"), "old"), ("bios-core-image", "ata-b", "old")]
    assert host.run() == ([("a",), ("b",)], 0)


def test_an_expected_core_image_that_cannot_be_made_writes_nothing(host, capsys):
    host.fails = {"grub2-mkimage"}
    assert host.run() == ([], 1)
    assert (
        capsys.readouterr().err
        == "still not healthy: bios-expected-core-image is unreadable: grub2-mkimage: it broke\n"
    )


@pytest.mark.parametrize("name", ["(hostdisk//dev/nvme0n1,gpt2)", "(hd0,gpt2)"])
def test_the_core_image_of_a_host_with_one_drive_names_no_drive(host, name):
    answers, asked = {"drive": f"{name}\n", "abstraction": "\n"}, []
    call = host.check.call

    def one_drive(*argv):
        if argv[0] == "grub2-mkimage":
            asked.append((argv[4], argv[11:]))
        return answers.get(argv[2], None) or call(*argv) if argv[0] == "grub2-probe" else call(*argv)

    host.check.call = one_drive
    host.check.expected_core()
    assert asked == [("(,gpt2)/grub2", ("ext2", "part_gpt", "biosdisk"))]
