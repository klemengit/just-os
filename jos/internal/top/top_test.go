package top

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseMeminfo(t *testing.T) {
	m := parseMeminfo(`MemTotal:       10000 kB
MemFree:         1000 kB
Buffers:          100 kB
Cached:          3000 kB
SwapTotal:       4000 kB
SwapFree:        1000 kB
Zswap:            200 kB
AnonPages:       2000 kB
Shmem:            500 kB
Slab:             700 kB
KernelStack:       20 kB
PageTables:        80 kB
HugePages_Total:    0
`, 300*1024)
	k := func(n uint64) uint64 { return n * 1024 }
	want := Mem{Total: k(10000), Programs: k(2000), RAMFiles: k(500), Zswap: k(500), Kernel: k(800),
		Cache: k(2600), Other: k(2600), Free: k(1000), SwapTotal: k(4000), SwapUsed: k(3000)}
	if m != want {
		t.Errorf("got %+v\nwant %+v", m, want)
	}
}

func TestRAMUsed(t *testing.T) {
	m := parseMeminfo("MemTotal: 10000 kB\nMemAvailable: 4000 kB\n", 0)
	if m.Used != 6000*1024 {
		t.Errorf("used %d", m.Used)
	}
	if m := parseMeminfo("MemTotal: 10000 kB\n", 0); m.Used != 0 {
		t.Errorf("used without MemAvailable: %d", m.Used)
	}
	const mb, total = 1 << 20, 31437 << 20
	for used, want := range map[uint64]string{
		7270 * mb: "7.1/30.7 GB",
		900 * mb:  "900 MB/30.7 GB",
		0:         "30.7 GB",
	} {
		if got := ramText(Mem{Total: total, Used: used}); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestParseStatus(t *testing.T) {
	p, uid := parseStatus("Name:\tWeb Content\nPPid:\t7\nUid:\t1000\t1000\t1000\t1000\nRssAnon:\t 10 kB\nVmSwap:\t 5 kB\n")
	if p.Name != "Web" || p.PPID != 7 || uid != 1000 || p.Bytes != 15*1024 {
		t.Errorf("got %+v uid %d", p, uid)
	}
}

func TestGroup(t *testing.T) {
	const mb = 1 << 20
	slice := "/user.slice/user-1000.slice/user@1000.service/app.slice/"
	p := func(pid, ppid int, name string, n uint64, cg string) Proc {
		return Proc{PID: pid, PPID: ppid, Name: name, Bytes: n * mb, Cgroup: cg}
	}
	procs := []Proc{
		p(10, 1, "systemd", 500, slice+"x"),
		p(20, 10, "Hyprland", 500, "/s"),
		p(30, 20, "brave-origin", 10, "/s"), // launcher
		p(31, 30, "brave", 200, "/s"),
		p(32, 31, "brave", 100, "/s"),
		p(40, 10, "herdr-core", 500, "/s"),
		p(41, 40, "bash", 5, "/s"), // hc terminal
		p(42, 41, "claude", 300, "/s"),
		p(43, 42, "node", 100, "/s"),
		p(50, 10, "syncthing", 150, slice+"syncthing.service"),
		p(60, 10, "python3", 150, slice+"run-u5.service"),
		p(70, 20, "waybar", 400, "/s"),
		p(80, 20, "tiny", 50, "/s"),
		p(90, 20, "sh", 1, "/s"), // base parent: the child counts on its own
		p(91, 90, "mpv", 120, "/s"),
	}
	got := group(procs, []Term{{PID: 41, Address: "t3", Title: "claude in x"}},
		[]Win{{31, "page"}}, map[int]float64{31: 2, 32: 3, 42: 10})
	want := []Program{
		{Kind: "terminal", ID: "t3", Name: "claude in x", Bytes: 405 * mb, CPU: 10},
		{Kind: "app", ID: "30", Name: "brave-origin", Bytes: 310 * mb, CPU: 5, Windows: 1, Title: "page"},
		{Kind: "service", ID: "run-u5.service", Name: "python3", Bytes: 150 * mb},
		{Kind: "service", ID: "syncthing.service", Name: "syncthing", Bytes: 150 * mb},
		{Kind: "app", ID: "91", Name: "mpv", Bytes: 120 * mb},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestTemperatures(t *testing.T) {
	root := t.TempDir()
	for path, v := range map[string]string{
		"hwmon/hwmon0/name": "coretemp", "hwmon/hwmon0/temp1_label": "Package id 0", "hwmon/hwmon0/temp1_input": "52000",
		"hwmon/hwmon0/temp2_label": "Core 0", "hwmon/hwmon0/temp2_input": "99000",
		"hwmon/hwmon1/name": "nvme", "hwmon/hwmon1/temp1_label": "Composite", "hwmon/hwmon1/temp1_input": "41850",
		"hwmon/hwmon1/temp2_label": "Sensor 1", "hwmon/hwmon1/temp2_input": "70000",
		"hwmon/hwmon2/name": "iwlwifi_1", "hwmon/hwmon2/temp1_input": "", // radio off
		"hwmon/hwmon3/name": "acpitz", "hwmon/hwmon3/temp1_input": "38000",
		"hwmon/hwmon4/name": "BAT0",
	} {
		p := filepath.Join(root, path)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(v+"\n"), 0o644)
	}
	want := []Temp{{"CPU", 52}, {"SSD", 41.85}, {"board", 38}}
	if got := temperatures(root); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	os.Remove(root + "/hwmon/hwmon0/name")
	os.MkdirAll(root+"/thermal/thermal_zone3", 0o755)
	os.WriteFile(root+"/thermal/thermal_zone3/type", []byte("x86_pkg_temp\n"), 0o644)
	os.WriteFile(root+"/thermal/thermal_zone3/temp", []byte("60000\n"), 0o644)
	if got := temperatures(root); len(got) == 0 || got[0] != (Temp{"CPU", 60}) {
		t.Errorf("fallback: got %v", got)
	}
}

func TestTree(t *testing.T) {
	got := tree(map[int]int{1: 0, 5: 1, 6: 5, 7: 5, 8: 7, 9: 1}, 5)
	if !slices.Equal(got, []int{5, 6, 7, 8}) {
		t.Errorf("got %v", got)
	}
}

// Spawns its own processes: a shell with two sleeps, one of them a grandchild.
func TestCloseTree(t *testing.T) {
	cmd := exec.Command("sh", "-c", "sleep 60 & sh -c 'sleep 60; :' & wait")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	time.Sleep(300 * time.Millisecond)
	if err := closeTree(cmd.Process.Pid, "other", time.Second); err == nil {
		t.Fatal("closed a process with another name")
	}
	parent := map[int]int{}
	for _, q := range pids() {
		if f := statFields(q); len(f) > 1 {
			var pp int
			fmt.Sscan(f[1], &pp)
			parent[q] = pp
		}
	}
	all := tree(parent, cmd.Process.Pid)
	if len(all) < 4 {
		t.Fatalf("tree %v", all)
	}
	if err := closeTree(cmd.Process.Pid, "sh", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	<-done
	for _, q := range all {
		if f := statFields(q); len(f) > 0 && f[0] != "Z" {
			t.Errorf("%d still runs", q)
		}
	}
}

func TestPrompt(t *testing.T) {
	st, _ := NewDemo().Snapshot()
	p := prompt(st)
	for _, want := range []string{"diagnose-high-cpu", "without asking", "CPU 27%", "programs: 6.4 GB",
		"claude in thesis (hc terminal t4): 1.9 GB, CPU 14%", "NVIDIA GPU asleep"} {
		if !strings.Contains(p, want) {
			t.Errorf("no %q in:\n%s", want, p)
		}
	}
	if strings.Contains(p, "bracket - FreeCAD") {
		t.Error("window title in the prompt")
	}
}

// stubHC puts a fake hc on PATH that records its arguments.
func stubHC(t *testing.T, script string) string {
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	sh := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> " + args + "\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, "hc"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return args
}

func TestAskAgent(t *testing.T) {
	args := stubHC(t, `echo '{"address":"t9z","state":"live"}'`)
	addr, err := askAgent("the task")
	if err != nil || addr != "t9z" {
		t.Fatal(addr, err)
	}
	b, _ := os.ReadFile(args)
	want := "run\n--bg\n--json\n--no-parent\n--cwd\n" + os.Getenv("HOME") + "\nclaude\nthe task\n"
	if string(b) != want {
		t.Errorf("hc got %q", b)
	}
	stubHC(t, "echo 'no core' >&2; exit 1")
	if _, err := askAgent("x"); err == nil || err.Error() != "no core" {
		t.Error(err)
	}
}

func TestCloseTerminal(t *testing.T) {
	args := stubHC(t, "")
	if err := NewSys().Close(Program{Kind: "terminal", ID: "t3"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(args); string(b) != "kill\nt3\n" {
		t.Errorf("hc got %q", b)
	}
}

func TestSleepingNvidiaNotQueried(t *testing.T) {
	dir := t.TempDir()
	dev := filepath.Join(dir, "0000:01:00.0")
	os.MkdirAll(dev+"/power", 0o755)
	os.WriteFile(dev+"/vendor", []byte("0x10de\n"), 0o644)
	os.WriteFile(dev+"/class", []byte("0x030200\n"), 0o644)
	os.WriteFile(dev+"/power/runtime_status", []byte("suspended\n"), 0o644)
	called := filepath.Join(dir, "called")
	os.WriteFile(filepath.Join(dir, "nvidia-smi"), []byte("#!/bin/sh\ntouch "+called+"\necho '3, 10, 4096, 40'\n"), 0o755)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	s := NewSys()
	if n := s.nvidia(dir); n == nil || !n.Asleep {
		t.Fatal(n)
	}
	if _, err := os.Stat(called); err == nil {
		t.Fatal("nvidia-smi ran on a sleeping card")
	}
	os.WriteFile(dev+"/power/runtime_status", []byte("active\n"), 0o644)
	if n := s.nvidia(dir); n == nil || !n.Known || n.MemTotal != 4096 {
		t.Fatal(n)
	}
}

func TestKeys(t *testing.T) {
	m := New(NewDemo(), time.Now())
	m.setLoaded(NewDemo().Snapshot())
	m.key("j")
	m.key("c")
	if !strings.Contains(m.Render(100, 24), "close claude in thesis? y/n") {
		t.Fatal(m.Render(100, 24))
	}
	if _, cmd := m.key("n"); cmd != nil || m.confirm != nil {
		t.Fatal("n did not cancel")
	}
	m.key("c")
	if _, cmd := m.key("y"); cmd == nil || m.busy != "closing claude in thesis" {
		t.Fatal("y did not close")
	}
	for _, k := range []string{"q", "esc"} {
		m.confirm = &Program{}
		if _, cmd := m.key(k); cmd == nil {
			t.Fatal(k, "did not quit")
		}
	}
	for _, size := range [][2]int{{120, 40}, {85, 24}, {60, 16}} {
		out := m.Render(size[0], size[1])
		if n := strings.Count(out, "\n") + 1; n != size[1] {
			t.Errorf("%v: %d lines", size, n)
		}
	}
}
