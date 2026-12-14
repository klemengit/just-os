package drives

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const sample = `{"blockdevices": [
 {"path":"/dev/sda","type":"disk","size":0,"hotplug":false,"rm":true,"label":null,"model":"SD/MMC CRW","mountpoint":null,"fstype":null,"tran":"usb"},
 {"path":"/dev/nvme0n1","type":"disk","size":256060514304,"hotplug":false,"rm":false,"label":null,"model":"SAMSUNG","mountpoint":null,"fstype":null,"tran":"nvme",
  "children":[{"path":"/dev/nvme0n1p1","type":"part","size":1000,"hotplug":false,"rm":false,"label":null,"model":null,"mountpoint":"/boot","fstype":"vfat","tran":null}]},
 {"path":"/dev/sdb","type":"disk","size":30752000000,"hotplug":"1","rm":"1","label":null,"model":"SanDisk Ultra ","mountpoint":null,"fstype":null,"tran":"usb",
  "children":[{"path":"/dev/sdb1","type":"part","size":30750000000,"hotplug":"1","rm":"1","label":"STICK","model":null,"mountpoint":"/run/media/u/STICK","fstype":"vfat","tran":null}]},
 {"path":"/dev/sdc","type":"disk","size":8000000000,"hotplug":true,"rm":false,"label":"RAW","model":null,"mountpoint":null,"fstype":"exfat","tran":"usb"}
]}`

func TestParse(t *testing.T) {
	ds, err := parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 {
		t.Fatalf("want 2 drives (empty reader and internal disk skipped), got %d", len(ds))
	}
	if ds[0].Model != "SanDisk Ultra" || len(ds[0].Parts) != 1 || ds[0].Parts[0].Mount != "/run/media/u/STICK" {
		t.Errorf("sdb parsed wrong: %+v", ds[0])
	}
	if len(ds[1].Parts) != 1 || ds[1].Parts[0].Path != "/dev/sdc" || ds[1].Parts[0].Label != "RAW" {
		t.Errorf("whole-disk filesystem not listed: %+v", ds[1])
	}
}

// lsblk nests partitions under their disk only when NAME is among the columns.
func TestColumnsHaveName(t *testing.T) {
	for _, c := range strings.Split(columns, ",") {
		if c == "NAME" {
			return
		}
	}
	t.Errorf("no NAME in %q", columns)
}

func TestHuman(t *testing.T) {
	for b, want := range map[int64]string{512: "512 B", 30_752_000_000: "30.8 GB", 1_000_204_886_016: "1.0 TB", 256_060_514_304: "256 GB"} {
		if got := human(b); got != want {
			t.Errorf("human(%d) = %q, want %q", b, got, want)
		}
	}
}

// ---- encrypted drives ----

const luksSample = `{"blockdevices": [
 {"path":"/dev/sdd","type":"disk","size":500107862016,"hotplug":true,"rm":false,"label":null,"model":"T7","mountpoint":null,"fstype":null,"tran":"usb",
  "children":[{"path":"/dev/sdd1","type":"part","size":500000000000,"hotplug":true,"rm":false,"label":null,"model":null,"mountpoint":null,"fstype":"crypto_LUKS","tran":null,
   "children":[{"path":"/dev/mapper/luks-1","type":"crypt","size":499984000000,"hotplug":false,"rm":false,"label":"Vault","model":null,"mountpoint":"/run/media/u/Vault","fstype":"ext4","tran":null}]}]},
 {"path":"/dev/sde","type":"disk","size":8000000000,"hotplug":true,"rm":false,"label":null,"model":"Raw","mountpoint":null,"fstype":"crypto_LUKS","tran":"usb"}
]}`

func TestParseUnlocked(t *testing.T) {
	ds, err := parse([]byte(luksSample))
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 || len(ds[0].Parts) != 2 {
		t.Fatalf("want the LUKS partition and its opened side, got %+v", ds)
	}
	if !ds[0].Parts[0].Encrypted() || ds[0].Parts[1].Parent != "/dev/sdd1" || ds[0].Parts[1].Mount != "/run/media/u/Vault" {
		t.Errorf("parsed wrong: %+v", ds[0].Parts)
	}
	if len(ds[1].Parts) != 1 || !ds[1].Parts[0].Encrypted() {
		t.Errorf("whole-disk LUKS not listed: %+v", ds[1].Parts)
	}
}

type call struct {
	args  string
	stdin string
}

// fakeRun records every udisksctl call and answers from a script.
func fakeRun(calls *[]call, answer func(args []string) (string, error)) runner {
	return func(stdin []byte, args ...string) (string, error) {
		*calls = append(*calls, call{strings.Join(args, " "), string(stdin)})
		return answer(args)
	}
}

func TestUnlockPassphraseOnStdinOnly(t *testing.T) {
	var calls []call
	s := &Sys{run: fakeRun(&calls, func([]string) (string, error) { return "Unlocked /dev/sdd1 as /dev/dm-0.", nil })}
	const pw = "s3cret pass"
	opened, err := s.Unlock("/dev/sdd1", []byte(pw))
	if err != nil || opened != "/dev/dm-0" {
		t.Fatalf("Unlock = %q, %v", opened, err)
	}
	if len(calls) != 1 || calls[0].args != "unlock -b /dev/sdd1 --key-file /dev/stdin" {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[0].stdin != pw {
		t.Errorf("stdin = %q, want the passphrase exactly, no newline", calls[0].stdin)
	}
	if strings.Contains(calls[0].args, "s3cret") {
		t.Error("passphrase in the arguments")
	}
}

func TestUnlockErrors(t *testing.T) {
	wrong := errors.New("Error unlocking /dev/sdd1: Failed to activate device: Operation not permitted")
	s := &Sys{run: func([]byte, ...string) (string, error) { return "", wrong }}
	_, err := s.Unlock("/dev/sdd1", []byte("hunter2"))
	if !errors.Is(err, ErrPassphrase) {
		t.Errorf("want ErrPassphrase, got %v", err)
	}
	other := errors.New("Not authorized to perform operation")
	s = &Sys{run: func([]byte, ...string) (string, error) { return "", other }}
	_, err = s.Unlock("/dev/sdd1", []byte("hunter2"))
	if errors.Is(err, ErrPassphrase) || err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("other errors pass through, without the passphrase: %v", err)
	}
}

// fake is a Backend that records the order of calls.
type fake struct {
	log      []string
	unlockEr error
	pass     string
}

func (f *fake) Drives() ([]Drive, error) { return nil, nil }
func (f *fake) Mount(dev string) (string, error) {
	f.log = append(f.log, "mount "+dev)
	return "/run/media/u/x", nil
}
func (f *fake) Unmount(dev string) error { f.log = append(f.log, "unmount "+dev); return nil }
func (f *fake) Lock(dev string) error    { f.log = append(f.log, "lock "+dev); return nil }
func (f *fake) PowerOff(d string) error  { f.log = append(f.log, "poweroff "+d); return nil }
func (f *fake) Unlock(dev string, pass []byte) (string, error) {
	f.log = append(f.log, "unlock "+dev)
	f.pass = string(pass)
	return "/dev/dm-0", f.unlockEr
}

func luksDrive() Drive {
	return Drive{Path: "/dev/sdd", Model: "T7", Size: 5e11, Parts: []Part{
		{Path: "/dev/sdd1", FSType: "crypto_LUKS", Size: 5e11},
	}}
}

func press(m *Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		default:
			msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func TestUnlockAndMountFlow(t *testing.T) {
	f := &fake{}
	m := New(f, []Drive{luksDrive()}, time.Now())
	m.cur = 1 // the partition row
	press(m, "m")
	if m.mode != modePass || m.passDev != "/dev/sdd1" {
		t.Fatalf("m on a locked partition must ask for the passphrase: mode %d dev %q", m.mode, m.passDev)
	}
	out := m.Render(60, 14)
	if !strings.Contains(out, "Passphrase") {
		t.Errorf("no prompt:\n%s", out)
	}
	cmd := press(m, "a", " ", "b", "enter")
	if strings.Contains(m.Render(60, 14), "a b") {
		t.Error("passphrase shown on screen")
	}
	msg := cmd().(opMsg)
	if msg.err != nil || f.pass != "a b" {
		t.Fatalf("err %v, passphrase got %q", msg.err, f.pass)
	}
	if got := strings.Join(f.log, ","); got != "unlock /dev/sdd1,mount /dev/dm-0" {
		t.Errorf("calls: %s", got)
	}
	if len(m.pass) != 0 || m.mode != modeList {
		t.Error("passphrase kept after enter")
	}
}

func TestWrongPassphraseRetries(t *testing.T) {
	f := &fake{unlockEr: ErrPassphrase}
	m := New(f, []Drive{luksDrive()}, time.Now())
	m.cur = 1
	press(m, "m")
	cmd := press(m, "x", "enter")
	m.Update(cmd())
	if m.mode != modePass || len(m.pass) != 0 || !strings.Contains(m.Render(60, 14), "Wrong passphrase") {
		t.Errorf("want the prompt again, empty, with a message:\n%s", m.Render(60, 14))
	}
	if cmd := press(m, "enter"); cmd != nil || m.passErr == "" {
		t.Error("enter on an empty passphrase must not call the backend")
	}
	press(m, "esc")
	if m.mode != modeList {
		t.Error("esc must leave the prompt")
	}
}

func TestEjectOrder(t *testing.T) {
	f := &fake{}
	d := Drive{Path: "/dev/sdd", Model: "T7", Parts: []Part{
		{Path: "/dev/sdd1", FSType: "crypto_LUKS"},
		{Path: "/dev/mapper/luks-1", FSType: "ext4", Parent: "/dev/sdd1", Mount: "/run/media/u/Vault"},
	}}
	m := New(f, []Drive{d}, time.Now())
	m.cur = 0
	msg := press(m, "e")().(opMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	want := "unmount /dev/mapper/luks-1,lock /dev/sdd1,poweroff /dev/sdd"
	if got := strings.Join(f.log, ","); got != want {
		t.Errorf("order: %s, want %s", got, want)
	}
}

func TestLongErrorIsWrapped(t *testing.T) {
	m := New(&fake{}, []Drive{luksDrive()}, time.Now())
	long := "Error unlocking /dev/sdd1: Failed to activate device: something went wrong with /run/media/user/AVeryLongNameWithoutAnySpaceInIt/and/more"
	m.status, m.isErr = long, true
	for _, w := range []int{40, 60} {
		out := m.Render(w, 16)
		for _, l := range strings.Split(out, "\n") {
			if lipgloss.Width(l) > w {
				t.Errorf("width %d: line too wide: %q", w, l)
			}
		}
		flat := strings.Join(strings.Fields(ansi.Strip(out)), "")
		if !strings.Contains(flat, strings.Join(strings.Fields(long), "")) {
			t.Errorf("width %d: message cut:\n%s", w, out)
		}
	}
}

func TestDemoUnlockLockCycle(t *testing.T) {
	d := NewDemo()
	if _, err := d.Unlock("/dev/sdd1", []byte("nope")); !errors.Is(err, ErrPassphrase) {
		t.Fatal("wrong passphrase must fail")
	}
	op, err := d.Unlock("/dev/sdd1", []byte("demo"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Mount(op); err != nil {
		t.Fatal(err)
	}
	if err := d.Lock("/dev/sdd1"); err == nil {
		t.Error("lock while mounted must fail")
	}
	d.Unmount(op)
	if err := d.Lock("/dev/sdd1"); err != nil {
		t.Fatal(err)
	}
	ds, _ := d.Drives()
	if len(ds[2].Parts) != 1 {
		t.Errorf("opened side still listed: %+v", ds[2].Parts)
	}
}
