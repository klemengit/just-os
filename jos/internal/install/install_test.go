package install

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const lsblkJSON = `{"blockdevices":[
 {"name":"sda","path":"/dev/sda","size":16000000000,"type":"disk","model":"USB Stick ","children":[
   {"name":"sda1","path":"/dev/sda1","size":"15000000000","type":"part","partn":1}]},
 {"name":"nvme0n1","path":"/dev/nvme0n1","size":512110190592,"type":"disk","model":"Samsung SSD","children":[
   {"name":"nvme0n1p2","path":"/dev/nvme0n1p2","size":100000000000,"type":"part","fstype":"crypto_LUKS","partlabel":"root","partn":2,"children":[{"name":"x","type":"crypt","size":1}]},
   {"name":"nvme0n1p1","path":"/dev/nvme0n1p1","size":2147483648,"type":"part","fstype":"vfat","label":"EFI","parttype":"C12A7328-F81F-11D2-BA4B-00A0C93EC93B","partn":1}]},
 {"name":"zram0","path":"/dev/zram0","size":8000000000,"type":"disk"},
 {"name":"loop0","path":"/dev/loop0","size":800000000,"type":"loop"},
 {"name":"sr0","path":"/dev/sr0","size":800000000,"type":"rom"}]}`

func TestParseLsblk(t *testing.T) {
	d, err := ParseLsblk([]byte(lsblkJSON), "/dev/sda1")
	if err != nil || len(d) != 1 {
		t.Fatalf("%v %v", d, err)
	}
	if d[0].Path != "/dev/nvme0n1" || len(d[0].Parts) != 2 || d[0].Parts[0].N != 1 {
		t.Errorf("%+v", d[0])
	}
	if !d[0].Parts[0].IsESP() || d[0].Parts[0].Name() != "EFI" || !d[0].Parts[1].IsLUKS() || d[0].Parts[1].Name() != "root" {
		t.Errorf("%+v", d[0].Parts)
	}
	all, _ := ParseLsblk([]byte(lsblkJSON), "")
	if len(all) != 2 || all[0].Model != "USB Stick" || all[0].Parts[0].Size != 15000000000 {
		t.Errorf("%+v", all)
	}
}

func TestParseBaseLst(t *testing.T) {
	in := "! model\n  pc105  Generic\n\n! layout\n  us              English (US)\n  si              Slovenian\n\n! variant\n  basic  us: Foo\n"
	got := ParseBaseLst(in)
	if len(got) != 2 || got[1] != (Item{"si", "Slovenian"}) {
		t.Errorf("%v", got)
	}
	km := ParseKbdModelMap("# c\nslovene si pc105 - -\nus us pc105+inet - x\nus2 us pc105 - -\n")
	if len(km) != 2 || km[0].Code != "si" || km[1].Code != "us" {
		t.Errorf("%v", km)
	}
}

func TestZones(t *testing.T) {
	for rel, want := range map[string]bool{
		"Europe/Ljubljana": true, "UTC": true, "Etc/GMT+5": true,
		"posix/Europe/Berlin": false, "right/UTC": false, "GMT": false, "zone.tab": false,
		"leapseconds": false, "tzdata.zi": false, "posixrules": false, "localtime": false, "Europe/zone.tab": false,
	} {
		if IsZoneName(rel) != want {
			t.Errorf("%s: want %v", rel, want)
		}
	}
	root := t.TempDir()
	for _, f := range []string{"Europe/Berlin", "UTC", "posix/UTC", "Europe/notzone"} {
		p := filepath.Join(root, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		body := "TZif2xxxx"
		if strings.HasSuffix(f, "notzone") {
			body = "hello"
		}
		os.WriteFile(p, []byte(body), 0o644)
	}
	os.Symlink(filepath.Join(root, "Europe/Berlin"), filepath.Join(root, "Europe", "Link"))
	if got := ListZones(root); !slices.Equal(got, []string{"Europe/Berlin", "Europe/Link", "UTC"}) {
		t.Errorf("%v", got)
	}
}

func TestValidation(t *testing.T) {
	for s, ok := range map[string]bool{"just-os": true, "a": true, "-a": false, "a_b": false, "": false, strings.Repeat("a", 64): false} {
		if ValidHost(s) != ok {
			t.Errorf("host %q", s)
		}
	}
	for s, ok := range map[string]bool{"alex": true, "_x-1": true, "Alex": false, "1a": false, "": false, strings.Repeat("a", 33): false} {
		if ValidUser(s) != ok {
			t.Errorf("user %q", s)
		}
	}
}

func TestValidEmail(t *testing.T) {
	for s, ok := range map[string]bool{"a@b.c": true, "a b@c": false, "a@": false, "@b": false, "a@b@c": false, "": false} {
		if ValidEmail(s) != ok {
			t.Errorf("email %q", s)
		}
	}
}

func TestESPVerdict(t *testing.T) {
	if ok, _ := ESPVerdict(ESPInfo{Free: 2 * GiB}, false, false); !ok {
		t.Error("roomy esp")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: GiB / 2}, false, false); ok {
		t.Error("small esp")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: 2 * GiB, Kernel: true}, false, false); ok {
		t.Error("taken esp")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: 0, Kernel: true, Limine: true}, true, false); !ok {
		t.Error("old just-os esp in reinstall")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: 0, Kernel: true, Limine: true}, false, false); ok {
		t.Error("limine.conf only counts in reinstall")
	}
}

// Erasing the boot partition is not blocked by what is on it or by its free
// space, only by the size of the partition.
func TestESPVerdictClear(t *testing.T) {
	full := ESPInfo{Size: 2 * GiB, Free: 10 << 20, Kernel: true, Dirs: []string{"Microsoft"}}
	for _, re := range []bool{false, true} {
		if ok, why := ESPVerdict(full, re, true); !ok {
			t.Errorf("reinstall=%v: a full partition can be erased: %s", re, why)
		}
	}
	if ok, _ := ESPVerdict(ESPInfo{Size: 100 << 20, Free: 90 << 20}, false, true); ok {
		t.Error("a 100 MiB partition is too small, however empty")
	}
	if ok, _ := ESPVerdict(ESPInfo{Size: GiB / 2}, true, true); ok {
		t.Error("512 MiB is too small")
	}
	if ok, _ := ESPVerdict(ESPInfo{Size: GiB}, false, true); !ok {
		t.Error("1 GiB is enough")
	}
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		m[k] = v
	}
	return m
}

func TestEnv(t *testing.T) {
	base := Answers{Disk: "/dev/vda", Hostname: "h", User: "u", Password: "pw", Timezone: "Europe/Berlin", Layout: "fr", HomeURL: ""}

	a := base
	a.Mode, a.SamePass = "disk", true
	e := envMap(a.Env())
	if e["JOS_MODE"] != "disk" || e["JOS_CONFIRM"] != "/dev/vda" || e["JOS_LUKS_PASSWORD"] != "pw" || e["JOS_XKB_LAYOUT"] != "fr" {
		t.Errorf("%v", e)
	}
	if _, ok := e["JOS_PART"]; ok {
		t.Error("disk mode has no JOS_PART")
	}
	if v, ok := e["JOS_HOME_URL"]; !ok || v != "" {
		t.Error("JOS_HOME_URL always set")
	}
	if v, ok := e["JOS_GIT_NAME"]; !ok || v != "" {
		t.Error("JOS_GIT_NAME always set, empty when skipped")
	}
	b := base
	b.Mode, b.SamePass, b.GitName, b.GitEmail = "disk", true, "Ann Lee", "ann@x.org"
	if e := envMap(b.Env()); e["JOS_GIT_NAME"] != "Ann Lee" || e["JOS_GIT_EMAIL"] != "ann@x.org" {
		t.Errorf("%v", e)
	}

	a = base
	a.Mode, a.Part, a.ESP, a.DiskPassword = "part", "/dev/vda3", "/dev/vda1", "disk"
	e = envMap(a.Env())
	if e["JOS_CONFIRM"] != "/dev/vda3" || e["JOS_PART"] != "/dev/vda3" || e["JOS_ESP"] != "/dev/vda1" || e["JOS_LUKS_PASSWORD"] != "disk" || e["JOS_PASSWORD"] != "pw" {
		t.Errorf("%v", e)
	}

	if e["JOS_CLEAR_ESP"] != "0" {
		t.Errorf("the boot partition is kept unless asked: %v", e)
	}
	a.ClearESP = true
	if e = envMap(a.Env()); e["JOS_CLEAR_ESP"] != "1" || e["JOS_ESP"] != "/dev/vda1" || e["JOS_CONFIRM"] != "/dev/vda3" {
		t.Errorf("%v", e)
	}
	a.Mode, a.ESP = "disk", ""
	if e = envMap(a.Env()); e["JOS_CLEAR_ESP"] != "" || e["JOS_ESP"] != "" {
		t.Errorf("a whole disk has no JOS_CLEAR_ESP: %v", e)
	}
	a.Mode, a.ESP, a.ClearESP = "part", "/dev/vda1", false
	a.Mode, a.ExistingPass, a.SamePass = "reinstall", "old", true // the old password wins, "same" is not asked
	e = envMap(a.Env())
	if e["JOS_MODE"] != "reinstall" || e["JOS_LUKS_PASSWORD"] != "old" || e["JOS_CONFIRM"] != "/dev/vda3" {
		t.Errorf("%v", e)
	}

	m := MaskEnv(a.Env())
	if !slices.Contains(m, "JOS_PASSWORD=***") || !slices.Contains(m, "JOS_LUKS_PASSWORD=***") {
		t.Errorf("%v", m)
	}
}

func TestFindRepo(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "install"), 0o755)
	os.WriteFile(filepath.Join(root, "install", "jos-install"), nil, 0o755)
	if r, err := findRepo(root, "", ""); err != nil || r != root {
		t.Error(r, err)
	}
	if r, err := findRepo("", filepath.Join(root, "dist"), "/nonexistent"); err != nil || r != root {
		t.Error(r, err)
	}
	if r, err := findRepo("", "/usr/bin", root); err != nil || r != root {
		t.Error(r, err)
	}
	if _, err := findRepo(filepath.Join(root, "x"), "", ""); err == nil {
		t.Error("bad flag")
	}
}

func TestSysStart(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "install"), 0o755)
	script := "echo '==> one'; echo \"user=$JOS_USER\"; echo oops >&2; printf 'a\\rb\\n'; exit 3\n"
	os.WriteFile(filepath.Join(root, "install", "jos-install"), []byte(script), 0o755)
	job, err := (&Sys{Repo: root}).Start([]string{"JOS_USER=bob"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for l := range job.Lines {
		got = append(got, l)
	}
	if code := job.Wait(); code != 3 {
		t.Errorf("exit code %d", code)
	}
	want := []string{"==> one", "user=bob", "oops", "a", "b"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestKeymapFor(t *testing.T) {
	data := "# c\nslovene si pc105 - terminate:ctrl_alt_bksp\nus2 si pc105 foo -\nfr-latin9 fr pc105 - x\n"
	none := func(string) bool { return false }
	if got := KeymapFor("si", data, none); got != "slovene" {
		t.Error(got)
	}
	if got := KeymapFor("de", data, func(n string) bool { return n == "de" }); got != "de" {
		t.Error(got)
	}
	if got := KeymapFor("xx", data, none); got != "us" {
		t.Error(got)
	}
}

// A boot partition that can be kept, with something on it.
type roomyESP struct{ Demo }

func (roomyESP) CheckESP(string) (ESPInfo, error) {
	return ESPInfo{Free: 1800 << 20, Size: 2 * GiB, Dirs: []string{"Microsoft", "BOOT"}}, nil
}

func bootModel(t *testing.T, be Backend) *Model {
	m := New(be, true, time.Now())
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	m.step, m.disk = stDisk, m.disks[0]
	return m
}

func typeIn(m *Model, s string) {
	m.bootIn = s
	m.diskEnter()
}

// Part mode: the boot partition is kept unless the user chooses to erase it
// and then types its name; a wrong name changes nothing.
func TestBootScreenPart(t *testing.T) {
	m := bootModel(t, roomyESP{})
	m.dsub, m.pCur = dPart, 1 // /dev/vda2, an ext4 partition
	m.diskEnter()
	if m.dsub != dBoot || m.clearESP || m.pend != "part" {
		t.Fatalf("no boot screen: sub %d clear %v pend %q", m.dsub, m.clearESP, m.pend)
	}
	if !strings.Contains(m.Render(100, 34), "Microsoft") {
		t.Error("the screen does not say what is on the partition")
	}
	m.bootCur = 1 // erase
	m.diskEnter()
	if m.dsub != dBootAsk || m.clearESP {
		t.Fatalf("erasing needs its own question: sub %d clear %v", m.dsub, m.clearESP)
	}
	typeIn(m, "/dev/vda")
	if m.clearESP || m.dsub != dBootAsk || m.step != stDisk {
		t.Fatalf("a wrong name must change nothing: sub %d clear %v", m.dsub, m.clearESP)
	}
	typeIn(m, "/dev/vda1")
	if !m.clearESP || m.mode != "part" || m.step != stNames {
		t.Fatalf("typed name: clear %v mode %q step %d", m.clearESP, m.mode, m.step)
	}
	if e := envMap(m.answers().Env()); e["JOS_CLEAR_ESP"] != "1" || e["JOS_ESP"] != "/dev/vda1" {
		t.Errorf("%v", e)
	}
	m.step, m.confirm = stSummary, ""
	out := m.Render(100, 34)
	if !strings.Contains(out, "ERASED") || !strings.Contains(out, "/dev/vda1 boot partition, formatted") ||
		!strings.Contains(out, "Microsoft") {
		t.Errorf("the summary does not show the erase:\n%s", out)
	}
}

// Keeping is the default: Enter on the first choice leaves it off.
func TestBootScreenKeep(t *testing.T) {
	m := bootModel(t, roomyESP{})
	m.dsub, m.pCur = dPart, 1
	m.diskEnter()
	if m.bootCur != 0 {
		t.Fatal("the cursor should start on keeping it")
	}
	m.diskEnter()
	if m.clearESP || m.mode != "part" || m.step != stNames {
		t.Fatalf("clear %v mode %q step %d", m.clearESP, m.mode, m.step)
	}
	if e := envMap(m.answers().Env()); e["JOS_CLEAR_ESP"] != "0" {
		t.Errorf("%v", e)
	}
	m.step, m.confirm = stSummary, ""
	if out := m.Render(100, 34); !strings.Contains(out, "reused, not formatted") || strings.Contains(out, "formatted;") {
		t.Errorf("the summary:\n%s", out)
	}
	// Back out of the screen: nothing stays chosen.
	m = bootModel(t, roomyESP{})
	m.dsub, m.pCur = dPart, 1
	m.diskEnter()
	m.bootCur = 1
	m.diskEnter()
	typeIn(m, "/dev/vda1")
	m.gotoStep(stDisk, true)
	if m.mode != "" || m.dsub != dPart {
		t.Fatalf("back: mode %q sub %d", m.mode, m.dsub)
	}
	m.diskEnter() // pick the same partition again
	if m.clearESP {
		t.Error("an earlier choice to erase must not carry over")
	}
}

// The demo's boot partition holds other kernels, so it cannot be kept; erasing
// it works, and only after typing its name. Reinstall asks for the disk
// password after the boot screen.
func TestBootScreenBlockedAndReinstall(t *testing.T) {
	m := bootModel(t, Demo{})
	m.dsub, m.pCur = dPart, 1
	m.diskEnter()
	if m.dsub != dBoot || m.espWhy == "" || m.clearWhy != "" {
		t.Fatalf("sub %d keep %q erase %q", m.dsub, m.espWhy, m.clearWhy)
	}
	m.diskEnter() // keep it: refused
	if m.dsub != dBoot || m.step != stDisk || len(m.note) == 0 {
		t.Fatalf("a boot partition that cannot be kept must stay on the screen: sub %d", m.dsub)
	}
	m = bootModel(t, Demo{})
	m.dsub, m.pCur = dPart, 2 // /dev/vda3, encrypted
	m.diskEnter()
	m.kCur = 1 // reinstall
	m.diskEnter()
	if m.dsub != dBoot || m.pend != "reinstall" || m.espWhy != "" {
		t.Fatalf("reinstall keeps the old just-os boot files: sub %d pend %q keep %q", m.dsub, m.pend, m.espWhy)
	}
	m.bootCur = 1
	m.diskEnter()
	typeIn(m, "/dev/vda1")
	if m.dsub != dPass || !m.clearESP || m.mode != "" {
		t.Fatalf("sub %d clear %v mode %q", m.dsub, m.clearESP, m.mode)
	}
	// Esc from the password goes back to the boot screen and drops the choice.
	m.diskKey("esc")
	if m.dsub != dBoot {
		t.Fatalf("esc: sub %d", m.dsub)
	}
	// A partition that is too small cannot be erased either.
	m = bootModel(t, Demo{})
	m.disk.Parts[0].Size = 100 << 20
	m.dsub, m.pCur = dPart, 1
	m.diskEnter()
	m.bootCur = 1
	m.diskEnter()
	if m.dsub != dBoot || m.clearWhy == "" {
		t.Fatalf("a 100 MiB boot partition must not be erased: sub %d", m.dsub)
	}
}
