package top

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// nvidiaEvery limits nvidia-smi calls: each one counts as use of the card and
// would keep it from going to sleep if made at every refresh.
const nvidiaEvery = 15 * time.Second

// Sys reads the real machine. Snapshot is not safe to call concurrently.
type Sys struct {
	busy, total uint64 // previous /proc/stat
	ticks       map[int]uint64
	nv          Nvidia
	nvAt        time.Time
}

func NewSys() *Sys { return &Sys{} }

func read(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

func readInt(path string) (int, bool) {
	n, err := strconv.Atoi(read(path))
	return n, err == nil
}

// output runs a command and returns its stdout.
func output(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// cpuTimes returns busy and total jiffies of the first line of /proc/stat.
func cpuTimes(stat string) (busy, total uint64) {
	f := strings.Fields(strings.SplitN(stat, "\n", 2)[0])
	for i := 1; i < len(f) && i <= 8; i++ { // guest time is already in user
		n, _ := strconv.ParseUint(f[i], 10, 64)
		total += n
		if i != 4 && i != 5 { // idle, iowait
			busy += n
		}
	}
	return busy, total
}

// temperatures reads the sensors under root (/sys/class) that are there: CPU
// package, SSD, Wi-Fi and the board. The hottest one of a kind counts.
func temperatures(root string) []Temp {
	found := map[string]float64{}
	add := func(name, path string) {
		if n, ok := readInt(path); ok && n > 0 {
			found[name] = max(found[name], float64(n)/1000)
		}
	}
	dirs, _ := filepath.Glob(root + "/hwmon/hwmon*")
	for _, d := range dirs {
		driver := read(d + "/name")
		inputs, _ := filepath.Glob(d + "/temp*_input")
		for _, in := range inputs {
			label := read(strings.TrimSuffix(in, "_input") + "_label")
			first := filepath.Base(in) == "temp1_input"
			switch {
			case driver == "coretemp" && strings.HasPrefix(label, "Package"):
				add("CPU", in)
			case driver == "nvme" && (label == "Composite" || label == "" && first):
				add("SSD", in)
			case strings.HasPrefix(driver, "iwlwifi") && first:
				add("Wi-Fi", in)
			case driver == "acpitz" && first:
				add("board", in)
			}
		}
	}
	if _, ok := found["CPU"]; !ok {
		zones, _ := filepath.Glob(root + "/thermal/thermal_zone*")
		for _, z := range zones {
			if read(z+"/type") == "x86_pkg_temp" {
				add("CPU", z+"/temp")
			}
		}
	}
	var out []Temp
	for _, n := range []string{"CPU", "SSD", "Wi-Fi", "board"} {
		if c, ok := found[n]; ok {
			out = append(out, Temp{n, c})
		}
	}
	return out
}

func intelGPU() *Intel {
	cards, _ := filepath.Glob("/sys/class/drm/card[0-9]")
	for _, c := range cards {
		if read(c+"/device/vendor") != "0x8086" {
			continue
		}
		for _, f := range [][2]string{{"/gt/gt0/rps_act_freq_mhz", "/gt/gt0/rps_max_freq_mhz"}, {"/gt_act_freq_mhz", "/gt_max_freq_mhz"}} {
			act, ok := readInt(c + f[0])
			mx, ok2 := readInt(c + f[1])
			if ok && ok2 && mx > 0 {
				return &Intel{Act: act, Max: mx}
			}
		}
	}
	return nil
}

// nvidia never wakes the card: nvidia-smi runs only while sysfs says "active".
func (s *Sys) nvidia(pciDevices string) *Nvidia {
	devs, _ := filepath.Glob(pciDevices + "/*")
	for _, d := range devs {
		if read(d+"/vendor") != "0x10de" || !strings.HasPrefix(read(d+"/class"), "0x03") {
			continue
		}
		if read(d+"/power/runtime_status") != "active" {
			s.nvAt = time.Time{}
			return &Nvidia{Asleep: true}
		}
		if time.Since(s.nvAt) >= nvidiaEvery {
			s.nvAt = time.Now()
			out, err := output(2*time.Second, "nvidia-smi", "--query-gpu=utilization.gpu,memory.used,memory.total,temperature.gpu", "--format=csv,noheader,nounits")
			s.nv = Nvidia{}
			if err == nil {
				s.nv = parseNvidia(string(out))
			}
		}
		n := s.nv
		return &n
	}
	return nil
}

func parseNvidia(out string) Nvidia {
	f := strings.Split(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0], ",")
	if len(f) != 4 {
		return Nvidia{}
	}
	var v [4]int
	for i := range f {
		v[i], _ = strconv.Atoi(strings.TrimSpace(f[i]))
	}
	return Nvidia{Known: true, Util: v[0], MemUsed: v[1], MemTotal: v[2], Temp: v[3]}
}

func zramUsed() (used uint64) {
	devs, _ := filepath.Glob("/sys/block/zram*/mm_stat")
	for _, d := range devs {
		if f := strings.Fields(read(d)); len(f) > 2 {
			n, _ := strconv.ParseUint(f[2], 10, 64) // mem_used_total
			used += n
		}
	}
	return used
}

// statFields returns the fields of /proc/PID/stat after the name: state first.
func statFields(pid int) []string {
	s := read(fmt.Sprintf("/proc/%d/stat", pid))
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return nil
	}
	return strings.Fields(s[i+1:])
}

// parseStatus reads Name, PPid, Uid and memory from /proc/PID/status.
func parseStatus(text string) (p Proc, uid int) {
	uid = -1
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.Atoi(f[1])
		switch f[0] {
		case "Name:":
			p.Name = f[1]
		case "PPid:":
			p.PPID = n
		case "Uid:":
			uid = n
		case "RssAnon:", "VmSwap:":
			p.Bytes += uint64(n) * 1024
		}
	}
	return p, uid
}

func pids() []int {
	ents, _ := os.ReadDir("/proc")
	var out []int
	for _, e := range ents {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func processes(uid int) []Proc {
	var out []Proc
	for _, pid := range pids() {
		p, u := parseStatus(read(fmt.Sprintf("/proc/%d/status", pid)))
		if u != uid {
			continue
		}
		p.PID = pid
		if f := statFields(pid); len(f) > 12 {
			u, _ := strconv.ParseUint(f[11], 10, 64)
			st, _ := strconv.ParseUint(f[12], 10, 64)
			p.Ticks = u + st
		}
		for _, l := range strings.Split(read(fmt.Sprintf("/proc/%d/cgroup", pid)), "\n") {
			if c, ok := strings.CutPrefix(l, "0::"); ok {
				p.Cgroup = c
			}
		}
		out = append(out, p)
	}
	return out
}

// terminals lists the live local hc terminals; none without hc.
func terminals() []Term {
	b, err := output(3*time.Second, "hc", "ls", "--json")
	if err != nil {
		return nil
	}
	var l struct {
		Terminals []struct{ Address, State string }
	}
	if json.Unmarshal(b, &l) != nil {
		return nil
	}
	res := make([]Term, len(l.Terminals))
	var wg sync.WaitGroup
	for i, t := range l.Terminals {
		if t.State != "live" || strings.Contains(t.Address, "/") {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, err := output(3*time.Second, "hc", "get", t.Address, "--json")
			var g struct {
				PID        int
				Cwd        string
				Foreground struct{ Name string }
			}
			if err != nil || json.Unmarshal(b, &g) != nil {
				return
			}
			name := g.Foreground.Name
			if name == "" {
				name = "terminal"
			}
			res[i] = Term{PID: g.PID, Address: t.Address, Title: name + " in " + filepath.Base(g.Cwd)}
		}()
	}
	wg.Wait()
	return res
}

func windows() []Win {
	b, err := output(3*time.Second, "hyprctl", "clients", "-j")
	if err != nil {
		return nil
	}
	var l []struct {
		PID   int
		Title string
	}
	if json.Unmarshal(b, &l) != nil {
		return nil
	}
	var out []Win
	for _, c := range l {
		title := []rune(strings.NewReplacer("\t", " ", "\n", " ").Replace(c.Title))
		out = append(out, Win{c.PID, string(title[:min(len(title), 40)])})
	}
	return out
}

func (s *Sys) Snapshot() (State, error) {
	meminfo, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return State{}, err
	}
	st := State{Mem: parseMeminfo(string(meminfo), zramUsed()), CPU: CPU{Pct: -1}, Temps: temperatures("/sys/class")}
	var fs syscall.Statfs_t
	if syscall.Statfs("/tmp", &fs) == nil && fs.Type == 0x01021994 { // tmpfs
		st.Mem.Tmp = (fs.Blocks - fs.Bfree) * uint64(fs.Bsize)
	}
	fmt.Sscan(read("/proc/loadavg"), &st.CPU.Load1, &st.CPU.Load5, &st.CPU.Load15)
	st.Intel = intelGPU()
	st.Nvidia = s.nvidia("/sys/bus/pci/devices")
	if g := st.Nvidia; g != nil && g.Known && g.Temp > 0 { // 0 while the card wakes up
		st.Temps = append(st.Temps, Temp{"NVIDIA", float64(g.Temp)})
	}

	terms, wins := terminals(), windows()
	busy, total := cpuTimes(read("/proc/stat"))
	procs := processes(os.Getuid())
	dt := float64(total - s.total)
	cpu := map[int]float64{}
	ticks := map[int]uint64{}
	for _, p := range procs {
		ticks[p.PID] = p.Ticks
		if old, ok := s.ticks[p.PID]; ok && p.Ticks >= old && dt > 0 {
			cpu[p.PID] = 100 * float64(p.Ticks-old) / dt
		}
	}
	if s.total > 0 && dt > 0 {
		st.CPU.Pct = min(100, 100*float64(busy-s.busy)/dt)
	}
	s.busy, s.total, s.ticks = busy, total, ticks
	st.Programs = group(procs, terms, wins, cpu)
	return st, nil
}

var errStillRunning = errors.New("it may be asking something, or has to be closed by hand")

// Close does what close() of bin/jos-memory does.
func (s *Sys) Close(p Program) error {
	switch p.Kind {
	case "terminal":
		_, err := output(10*time.Second, "hc", "kill", p.ID)
		if err != nil {
			return errStillRunning
		}
	case "service":
		if _, err := output(100*time.Second, "systemctl", "--user", "stop", p.ID); err != nil {
			return errStillRunning
		}
	case "app":
		pid, err := strconv.Atoi(p.ID)
		if err != nil || pid <= 1 {
			return fmt.Errorf("bad PID %q", p.ID)
		}
		return closeTree(pid, p.Name, 5*time.Second)
	}
	return nil
}

// closeTree sends SIGTERM to the whole process tree: the listed process may be
// a launcher whose memory is really its children's.
func closeTree(pid int, name string, wait time.Duration) error {
	// Still the same program? The list may have been open for a while.
	if p, _ := parseStatus(read(fmt.Sprintf("/proc/%d/status", pid))); p.Name != name {
		return fmt.Errorf("it is no longer running")
	}
	parent := map[int]int{}
	for _, q := range pids() {
		if f := statFields(q); len(f) > 1 {
			parent[q], _ = strconv.Atoi(f[1])
		}
	}
	all := tree(parent, pid)
	for _, q := range all {
		_ = syscall.Kill(q, syscall.SIGTERM)
	}
	for end := time.Now().Add(wait); ; {
		alive := false
		for _, q := range all {
			// a zombie has ended, only its parent has not collected it
			if f := statFields(q); len(f) > 0 && f[0] != "Z" {
				alive = true
			}
		}
		if !alive {
			return nil
		}
		if time.Now().After(end) {
			return errStillRunning
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (s *Sys) Ask(task string) (string, error) { return askAgent(task) }
