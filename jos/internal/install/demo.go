package install

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Demo is a fake backend: it touches nothing.
type Demo struct {
	net *demoNet
	*fakePrefetch
}

// NewDemo returns the fake backend. It starts offline with a few Wi-Fi
// networks (password: demodemo); JOS_DEMO_ONLINE=1 starts it online.
func NewDemo() Demo {
	return Demo{&demoNet{online: os.Getenv("JOS_DEMO_ONLINE") != ""}, &fakePrefetch{}}
}

type demoNet struct {
	mu        sync.Mutex
	online    bool
	connected string
}

// Offline: JOS_DEMO_OFFLINE=1 plays the offline ISO.
func (Demo) Offline() bool { return os.Getenv("JOS_DEMO_OFFLINE") != "" }

func (d Demo) Online() error {
	time.Sleep(600 * time.Millisecond)
	d.net.mu.Lock()
	defer d.net.mu.Unlock()
	if !d.net.online {
		return errors.New("cannot reach an Arch mirror (demo)")
	}
	return nil
}

func (d Demo) Wifi() (WifiState, error) {
	d.net.mu.Lock()
	defer d.net.mu.Unlock()
	nets := []WifiNet{
		{SSID: "Home", Strength: 82, Sec: "psk"},
		{SSID: "Cafe (no internet)", Strength: 64, Sec: "open"},
		{SSID: "Neighbour", Strength: 41, Sec: "psk"},
		{SSID: "eduroam", Strength: 30, Sec: "8021x"},
		{SSID: "Far away", Strength: 8, Sec: "psk"},
	}
	for i := range nets {
		nets[i].Connected = nets[i].SSID == d.net.connected
	}
	return WifiState{Device: "wlan0", Networks: nets}, nil
}

func (d Demo) WifiScan() (WifiState, error) {
	time.Sleep(1200 * time.Millisecond)
	return d.Wifi()
}

// WifiConnect: "Home" and "Neighbour" take the password demodemo and bring the
// internet; the open cafe connects without internet; 802.1X is refused.
func (d Demo) WifiConnect(n WifiNet, pass string) error {
	time.Sleep(1500 * time.Millisecond)
	d.net.mu.Lock()
	defer d.net.mu.Unlock()
	switch {
	case n.Sec == "8021x":
		return errors.New("this kind of network is not supported here")
	case n.Secured() && pass != "demodemo":
		return ErrWrongPass
	}
	d.net.connected = n.SSID
	d.net.online = n.Secured()
	return nil
}

func (Demo) Disks() ([]Disk, error) {
	return []Disk{
		{Path: "/dev/vda", Model: "Demo NVMe 512", Size: 476 * GiB, Parts: []Part{
			{Path: "/dev/vda1", Size: 2 * GiB, FS: "vfat", PartLabel: "EFI", PartType: espType, N: 1},
			{Path: "/dev/vda2", Size: 120 * GiB, FS: "ext4", Label: "data", N: 2},
			{Path: "/dev/vda3", Size: 200 * GiB, FS: "crypto_LUKS", PartLabel: "root", N: 3},
			{Path: "/dev/vda4", Size: 8 * GiB, FS: "swap", N: 4},
			{Path: "/dev/vda5", Size: 146 * GiB, FS: "ntfs", Label: "Windows", N: 5},
		}},
		{Path: "/dev/vdb", Model: "Demo SATA 64", Size: 64 * GiB, Parts: []Part{
			{Path: "/dev/vdb1", Size: 64 * GiB, FS: "ext4", N: 1},
		}},
	}, nil
}

func (Demo) CheckESP(esp string) (ESPInfo, error) {
	return ESPInfo{Free: 1800 << 20, Size: 2 * GiB, Kernel: true, Limine: true,
		Dirs: []string{"BOOT", "Microsoft", "limine"}, Kernels: []string{"vmlinuz-linux"}}, nil
}

func (Demo) CheckLUKS(part, password string) ([]string, error) {
	if password != "demo" {
		return nil, errors.New("Wrong password, or this is not an encrypted just-os disk. (demo: the password is demo)")
	}
	return []string{"alex"}, nil
}

func (Demo) Zones() []string {
	if z := ListZones("/usr/share/zoneinfo"); len(z) > 0 {
		return z
	}
	return []string{"America/New_York", "Europe/Berlin", "Europe/Ljubljana", "UTC"}
}

func (Demo) Layouts() []Item {
	if b, err := os.ReadFile("/usr/share/X11/xkb/rules/base.lst"); err == nil {
		if l := ParseBaseLst(string(b)); len(l) > 0 {
			return l
		}
	}
	return []Item{{"de", "German"}, {"fr", "French"}, {"si", "Slovenian"}, {"us", "English (US)"}}
}

func (Demo) CfdiskCmd(disk string) *exec.Cmd {
	return exec.Command("sh", "-c", `echo "(demo) cfdisk $1 would run here"; sleep 1`, "sh", disk)
}

// Start plays a short fake install. A computer name of "fail" makes it fail.
func (Demo) Start(env []string) (*Job, error) {
	fail := false
	for _, e := range env {
		if e == "JOS_HOSTNAME=fail" {
			fail = true
		}
	}
	lines := make(chan string, 8)
	killed := make(chan struct{})
	go func() {
		defer close(lines)
		say := func(l string) bool {
			select {
			case <-killed:
				return false
			case <-time.After(700 * time.Millisecond):
			}
			lines <- l
			return true
		}
		for _, l := range []string{"==> Partitioning", "==> Encrypting the disk", "==> Making the file system",
			"==> Installing packages", "pacstrap: this is a details line", "==> Setting up the boot menu"} {
			if !say(l) {
				return
			}
		}
		if fail {
			lines <- "error: could not install package foo"
			lines <- "jos-install: failed (demo)"
		}
	}()
	return &Job{
		Lines: lines,
		Wait: func() int {
			if fail {
				return 1
			}
			return 0
		},
		Kill: func() { close(killed) },
	}, nil
}

func (Demo) Reboot() error { return nil }

func (Demo) Loadkeys(layout string) string { return layout }
func (Demo) CurrentKeymap() string         { return "us" }
