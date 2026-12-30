// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package prove

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	stays = "nvme-QEMU_NVMe_Ctrl_VMSYS0001"
	goes  = "nvme-QEMU_NVMe_Ctrl_VMNEW00001"
)

// staysOn asks about the drive that stays of a UEFI mirror in a VM that answers as it was recorded, after the edits: pairs of an expression and its replacement.
func staysOn(t *testing.T, edits ...string) (Stays, string) {
	t.Helper()
	return askedOn(t, MirrorStays, edits...)
}

func askedOn(t *testing.T, ask func(context.Context, tool.Env, string, string) (Stays, error), edits ...string) (Stays, string) {
	t.Helper()
	raw, err := os.ReadFile("../../../tests/scripts/fixtures/prove-mirror-uefi/whole.txt")
	if err != nil {
		t.Fatal(err)
	}
	answer := string(raw)
	for i := 0; i < len(edits); i += 2 {
		edited := regexp.MustCompile("(?m)"+edits[i]).ReplaceAllString(answer, edits[i+1])
		if edited == answer {
			t.Fatalf("%q changes nothing", edits[i])
		}
		answer = edited
	}
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0o644)
	write(t, filepath.Join(root, "topology", "hosts", "m.yaml"), "name: m\naddress: 192.0.2.7\nstorage:\n  arrays: { system: { raid: 1, drives: ["+stays+", "+goes+"] } }\n  system: { on: system }\n  volume_groups: { vms: { on: system } }\n", 0o644)
	write(t, filepath.Join(root, "answer"), answer, 0o644)
	log := stub(t, "ssh", `echo "$*" >"$log"; cat `+filepath.Join(root, "answer"))
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ask(t.Context(), env, "m", goes)
	if err != nil {
		t.Fatal(err)
	}
	asked, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return got, string(asked)
}

func TestTheDriveThatStaysPassesWhateverTheOtherOneHolds(t *testing.T) {
	for name, edits := range map[string][]string{
		"both whole":                  nil,
		"the other failed":            {`^(member md\d+ nvme1n1p\d) in_sync`, "$1 faulty", `degraded=0`, "degraded=1"},
		"the other being copied to":   {`^(member md126 nvme1n1p3) in_sync`, "$1 spare", `action=idle`, "action=recover"},
		"the other has no boot entry": {`(?s)^efi Boot000C[^\n]*\n`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, asked := staysOn(t, edits...)
			if want := (Stays{Passed: true, Said: "PASS"}); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
			if !strings.Contains(asked, "skip='"+goes+"'") {
				t.Errorf("the host was not told to leave %s alone", goes)
			}
		})
	}
}

func TestAnArrayOnTheOtherDriveAloneIsPassedOverOnlyWhenThatDriveIsFilled(t *testing.T) {
	onlyTheOther := []string{`^member md125 nvme0n1p4.*\n`, "", `^slave md125 nvme0n1p4\n`, ""}
	lacks := Stays{Said: "array md125 has no member on " + stays}
	if got, _ := askedOn(t, MirrorStays, onlyTheOther...); got != lacks {
		t.Errorf("to take the other out: got %+v, want %+v", got, lacks)
	}
	lost := Stays{Said: "the volume group vms sits on md125, which is not an array of the system drives"}
	if got, _ := askedOn(t, MirrorFills, onlyTheOther...); got != lost {
		t.Errorf("with a volume group of the host file on it: got %+v, want %+v", got, lost)
	}
	apart := append(slices.Clone(onlyTheOther), `^slave dm-2 md125`, "slave dm-2 md124")
	if got, _ := askedOn(t, MirrorFills, apart...); got != (Stays{Passed: true, Said: "PASS"}) {
		t.Errorf("to fill the other: got %+v, want a pass", got)
	}
}

func TestTheDriveThatStaysIsRefusedForItsOwnFaults(t *testing.T) {
	for name, c := range map[string]struct {
		edits []string
		want  Stays
	}{
		"its member is not whole": {
			[]string{`^(member md126 nvme0n1p3) in_sync`, "$1 faulty"},
			Stays{Said: "member nvme0n1p3 of md126 on " + stays + " is faulty, not in_sync"},
		},
		"the arrays are compared after a crash": {
			[]string{`action=idle`, "action=resync"},
			Stays{Said: "array md124 is busy with resync: wait for it to end"},
		},
		"it has no boot entry": {
			[]string{`(?s)^efi Boot0002[^\n]*\n`, ""},
			Stays{Boot: true, Said: "no active entry in the firmware's boot order names the EFI partition nvme0n1p1 of " + stays},
		},
		"its only entry is the generic one": {
			[]string{`^(efi Boot0002.*)almalinux.shimx64.efi`, "${1}BOOT\\BOOTX64.EFI"},
			Stays{Boot: true, Said: "no boot entry of " + stays + " names a loader of the installed system"},
		},
		"its entry names a file that is not there": {
			[]string{`^loader .*/almalinux/shimx64.efi\n`, ""},
			Stays{Boot: true, Said: `the boot entry of ` + stays + ` names \efi\almalinux\shimx64.efi, which is not on the EFI partition`},
		},
		"its entries name two loaders": {
			[]string{`^(efi Boot0004\*?).*`, "$1 other\tHD(1,GPT,201d1669-b1c3-4c57-bbad-0ad55af4c61a,0x800,0x80000)/\\EFI\\almalinux\\grubx64.efi"},
			Stays{Boot: true, Said: "the boot entries of " + stays + ` name two loaders: \efi\almalinux\shimx64.efi and \efi\almalinux\grubx64.efi`},
		},
		"the monitor does not run": {
			[]string{`^monitor active`, "monitor inactive"},
			Stays{Said: "mdmonitor is inactive, not active"},
		},
		"what an array does was cut short": {
			[]string{`action=idle`, "action=resyn"},
			Stays{Said: "cannot read what array md124 is doing: resyn"},
		},
		"both ids name one drive": {
			[]string{`^(drive ` + goes + `) .*`, "$1 nvme0n1"},
			Stays{Said: "the host file names one drive twice: " + stays + " and " + goes + " are both nvme0n1"},
		},
		"the answer was cut short": {
			[]string{`^end\n`, ""},
			Stays{Said: "the answer of m was cut short"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got, _ := staysOn(t, c.edits...); got != c.want {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestAHostThatNeverEndsItsAnswerIsNoVerdict(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0o644)
	write(t, filepath.Join(root, "topology", "hosts", "m.yaml"), "name: m\naddress: 192.0.2.7\nstorage:\n  arrays: { system: { raid: 1, drives: ["+stays+", "+goes+"] } }\n  system: { on: system }\n", 0o644)
	stub(t, "ssh", "exec sleep 60")
	t.Setenv("MIRROR_LIMIT", "1")
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := MirrorStays(t.Context(), env, "m", goes); !errors.Is(err, ErrNoAnswer) || got != (Stays{}) {
		t.Errorf("got %+v, %v", got, err)
	}
}
