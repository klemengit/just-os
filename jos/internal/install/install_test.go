package install

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
	if ok, _ := ESPVerdict(ESPInfo{Free: 2 * GiB}, false); !ok {
		t.Error("roomy esp")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: GiB / 2}, false); ok {
		t.Error("small esp")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: 2 * GiB, Kernel: true}, false); ok {
		t.Error("taken esp")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: 0, Kernel: true, Limine: true}, true); !ok {
		t.Error("old just-os esp in reinstall")
	}
	if ok, _ := ESPVerdict(ESPInfo{Free: 0, Kernel: true, Limine: true}, false); ok {
		t.Error("limine.conf only counts in reinstall")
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
