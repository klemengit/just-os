// Package install is `jos install`: the friendly front end of install/jos-install.
// It asks the questions, then runs the bash engine with the answers as environment
// variables and shows its progress. The engine does all the disk work.
package install

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	GiB        = int64(1) << 30
	MinPart    = 20 * GiB // smallest partition we install into
	MinESPFree = 1 * GiB  // free space the boot partition needs

	espType = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"

	DefaultZone   = "Europe/Ljubljana"
	DefaultLayout = "us"
)

// Part is one partition of a disk.
type Part struct {
	Path      string
	Size      int64
	FS        string
	Label     string
	PartLabel string
	PartType  string
	N         int
}

// IsESP says whether it is an EFI system partition (the boot partition).
func (p Part) IsESP() bool { return strings.EqualFold(p.PartType, espType) }

// IsLUKS says whether it holds an encrypted volume.
func (p Part) IsLUKS() bool { return p.FS == "crypto_LUKS" }

// Name is the label, else the partition label.
func (p Part) Name() string {
	if p.Label != "" {
		return p.Label
	}
	return p.PartLabel
}

// Disk is a whole disk with its partitions.
type Disk struct {
	Path  string
	Model string
	Size  int64
	Parts []Part
}

// ESPs returns the EFI system partitions of the disk.
func (d Disk) ESPs() []Part {
	var out []Part
	for _, p := range d.Parts {
		if p.IsESP() {
			out = append(out, p)
		}
	}
	return out
}

// ESPInfo is what mounting a boot partition read-only showed.
type ESPInfo struct {
	Free    int64
	Size    int64    // the partition's size (what clearing it is measured by)
	Kernel  bool     // vmlinuz-linux at its root: another Arch install keeps kernels there
	Limine  bool     // limine.conf at its root: old just-os boot files
	Dirs    []string // the folders under EFI/: one per boot loader (Microsoft, limine, ...)
	Kernels []string // vmlinuz* files at its root
}

// Item is one entry of a pick list.
type Item struct{ Code, Desc string }

// Job is a running engine. Lines closes when the engine's output ends; Wait
// then gives the exit code.
type Job struct {
	Lines <-chan string
	Wait  func() int
	Kill  func()
}

// Backend is everything the wizard needs from the system.
type Backend interface {
	Disks() ([]Disk, error)
	CheckESP(esp string) (ESPInfo, error)
	// CheckLUKS opens the partition read-only with the password and returns the
	// folder names in @home. It errors when the password is wrong or the
	// partition is not a just-os install.
	CheckLUKS(part, password string) (users []string, err error)
	Zones() []string
	Layouts() []Item
	// CfdiskCmd is the command the wizard hands the terminal to.
	CfdiskCmd(disk string) *exec.Cmd
	// Loadkeys loads the console keymap for an XKB layout and returns its name.
	Loadkeys(layout string) string
	// CurrentKeymap is the console keymap in use now (us by default).
	CurrentKeymap() string
	Start(env []string) (*Job, error)
	Reboot() error

	// Online is nil when an Arch mirror answers.
	Online() error
	// Wifi lists the networks iwd knows now; WifiScan scans first.
	Wifi() (WifiState, error)
	WifiScan() (WifiState, error)
	// WifiConnect blocks until connected; ErrWrongPass when the password is refused.
	WifiConnect(n WifiNet, password string) error

	// Offline is true on an offline ISO (make-iso --offline): every package
	// is on the stick, so the network is optional.
	Offline() bool

	// Prefetch starts the package download (install/jos-prefetch) in the
	// background; again while it runs or after it finished, it does nothing.
	Prefetch()
	PrefetchStatus() Prefetch
}

// ---- lsblk ----

type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		*f = flexInt(n)
	}
	return nil
}

type lsblkDev struct {
	Path      string     `json:"path"`
	Name      string     `json:"name"`
	Size      flexInt    `json:"size"`
	Type      string     `json:"type"`
	FSType    string     `json:"fstype"`
	Label     string     `json:"label"`
	PartLabel string     `json:"partlabel"`
	PartType  string     `json:"parttype"`
	PartN     flexInt    `json:"partn"`
	Model     string     `json:"model"`
	Children  []lsblkDev `json:"children"`
}

func (d lsblkDev) path() string {
	if d.Path != "" {
		return d.Path
	}
	return "/dev/" + d.Name
}

func (d lsblkDev) holds(path string) bool {
	if d.path() == path {
		return true
	}
	for _, c := range d.Children {
		if c.holds(path) {
			return true
		}
	}
	return false
}

// ParseLsblk reads the JSON of `lsblk -J -b` and returns the disks the install
// may use: real disks only, never the one holding the live system (liveSrc is
// the device /run/archiso/bootmnt is mounted from, "" when unknown).
func ParseLsblk(data []byte, liveSrc string) ([]Disk, error) {
	var top struct {
		Blockdevices []lsblkDev `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, err
	}
	var out []Disk
	for _, d := range top.Blockdevices {
		if d.Type != "disk" || d.Size < 1<<30 { // under 1 GiB: no room for a system (cloud-init seeds, card readers)
			continue
		}
		if strings.HasPrefix(d.Name, "zram") || strings.HasPrefix(d.Name, "loop") || strings.HasPrefix(d.Name, "ram") {
			continue
		}
		if liveSrc != "" && d.holds(liveSrc) {
			continue
		}
		disk := Disk{Path: d.path(), Model: strings.TrimSpace(d.Model), Size: int64(d.Size)}
		for _, c := range d.Children {
			if c.Type != "part" {
				continue
			}
			disk.Parts = append(disk.Parts, Part{
				Path: c.path(), Size: int64(c.Size), FS: c.FSType,
				Label: c.Label, PartLabel: c.PartLabel,
				PartType: strings.ToLower(c.PartType), N: int(c.PartN),
			})
		}
		sort.SliceStable(disk.Parts, func(i, j int) bool { return disk.Parts[i].N < disk.Parts[j].N })
		out = append(out, disk)
	}
	return out, nil
}

// ---- time zones and keyboard layouts ----

var zoneSkipBase = map[string]bool{
	"leapseconds": true, "tzdata.zi": true, "posixrules": true, "localtime": true,
	"SECURITY": true, "+VERSION": true,
}

// IsZoneName says whether a path under /usr/share/zoneinfo is a zone name worth listing.
func IsZoneName(rel string) bool {
	if strings.HasPrefix(rel, "posix/") || strings.HasPrefix(rel, "right/") {
		return false
	}
	base := filepath.Base(rel)
	if zoneSkipBase[base] || strings.Contains(base, ".") {
		return false
	}
	return rel == "UTC" || strings.Contains(rel, "/")
}

// ListZones walks a zoneinfo directory and returns the sorted zone names.
func ListZones(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if rel == "posix" || rel == "right" {
				return filepath.SkipDir
			}
			return nil
		}
		if !IsZoneName(rel) {
			return nil
		}
		f, err := os.Open(p) // follows symlinks; a real zone file starts with TZif
		if err != nil {
			return nil
		}
		var magic [4]byte
		_, _ = io.ReadFull(f, magic[:])
		f.Close()
		if string(magic[:]) == "TZif" {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// ParseBaseLst reads the "! layout" section of the XKB rules list.
func ParseBaseLst(data string) []Item {
	var out []Item
	in := false
	for _, l := range strings.Split(data, "\n") {
		if strings.HasPrefix(l, "!") {
			in = strings.TrimSpace(strings.TrimPrefix(l, "!")) == "layout"
			continue
		}
		if !in || strings.TrimSpace(l) == "" {
			continue
		}
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		out = append(out, Item{Code: f[0], Desc: strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), f[0]))})
	}
	return out
}

// ParseKbdModelMap is the fallback: the unique 2nd column of kbd-model-map.
func ParseKbdModelMap(data string) []Item {
	seen := map[string]bool{}
	var out []Item
	for _, l := range strings.Split(data, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if len(f) < 2 || seen[f[1]] {
			continue
		}
		seen[f[1]] = true
		out = append(out, Item{Code: f[1]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// ---- answers and the engine environment ----

var (
	hostRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,62}$`)
	userRe  = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)
)

func ValidHost(s string) bool { return hostRe.MatchString(s) }
func ValidUser(s string) bool { return userRe.MatchString(s) }

// ValidEmail is a loose check: something@something.
func ValidEmail(s string) bool { return emailRe.MatchString(s) }

const (
	HostRule  = "Letters, digits and - only, starting with a letter or digit (63 at most)."
	EmailRule = "An email address looks like name@example.com."
	UserRule  = "Lower case letters, digits, _ and - only, starting with a letter or _."
)

// Answers is everything the wizard collected.
type Answers struct {
	Mode         string // "disk", "part" or "reinstall"
	Disk         string
	Part         string
	ESP          string
	ClearESP     bool // format the boot partition (part and reinstall only)
	Hostname     string
	User         string
	Password     string
	SamePass     bool   // the disk password is the user password
	DiskPassword string // used when not SamePass
	ExistingPass string // reinstall: the current disk password from step 1
	Timezone     string
	Layout       string
	HomeURL      string
	GitName      string // optional: the user's global git name
	GitEmail     string // optional: and email
}

// Confirm is what the user types to start: the disk, or the partition.
func (a Answers) Confirm() string {
	if a.Mode == "disk" {
		return a.Disk
	}
	return a.Part
}

// Env returns the JOS_* variables the engine reads.
func (a Answers) Env() []string {
	luks := a.DiskPassword
	switch {
	case a.Mode == "reinstall":
		luks = a.ExistingPass
	case a.SamePass:
		luks = a.Password
	}
	env := []string{"JOS_MODE=" + a.Mode, "JOS_DISK=" + a.Disk}
	if a.Mode != "disk" {
		clear := "0"
		if a.ClearESP {
			clear = "1"
		}
		env = append(env, "JOS_PART="+a.Part, "JOS_ESP="+a.ESP, "JOS_CLEAR_ESP="+clear)
	}
	return append(env,
		"JOS_HOSTNAME="+a.Hostname,
		"JOS_USER="+a.User,
		"JOS_PASSWORD="+a.Password,
		"JOS_LUKS_PASSWORD="+luks,
		"JOS_TIMEZONE="+a.Timezone,
		"JOS_XKB_LAYOUT="+a.Layout,
		"JOS_HOME_URL="+a.HomeURL,
		"JOS_GIT_NAME="+a.GitName,
		"JOS_GIT_EMAIL="+a.GitEmail,
		"JOS_CONFIRM="+a.Confirm(),
	)
}

// MaskEnv hides the passwords for --dry-run.
func MaskEnv(env []string) []string {
	out := make([]string, len(env))
	for i, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if k == "JOS_PASSWORD" || k == "JOS_LUKS_PASSWORD" {
			e = k + "=***"
		}
		out[i] = e
	}
	return out
}

// ESPVerdict decides whether a boot partition can be used. Kept as it is, it
// needs free room and no other Arch kernels. Cleared (formatted), only its
// own size counts: whatever is on it goes.
func ESPVerdict(i ESPInfo, reinstall, clear bool) (ok bool, why string) {
	if clear {
		if i.Size < MinESPFree {
			return false, fmt.Sprintf("the partition is only %s, it needs 1 GiB for kernels and snapshot boot entries", Human(i.Size))
		}
		return true, ""
	}
	if reinstall && i.Limine {
		return true, ""
	}
	if i.Free < MinESPFree {
		return false, fmt.Sprintf("only %s free, it needs 1 GiB for kernels and snapshot boot entries", Human(i.Free))
	}
	if i.Kernel {
		return false, "another Arch install keeps its kernels there"
	}
	return true, ""
}

// Human formats a size in bytes.
func Human(n int64) string {
	switch {
	case n >= 1<<40:
		return fmt.Sprintf("%.1f TiB", float64(n)/float64(int64(1)<<40))
	case n >= GiB:
		return fmt.Sprintf("%.1f GiB", float64(n)/float64(GiB))
	}
	return fmt.Sprintf("%d MiB", n>>20)
}

// findRepo locates the just-os repo: the flag, the parent of the executable's
// directory, the current directory, then /root/just-os.
func findRepo(flag, exeDir, cwd string) (string, error) {
	has := func(d string) bool {
		st, err := os.Stat(filepath.Join(d, "install", "jos-install"))
		return err == nil && !st.IsDir()
	}
	if flag != "" {
		if has(flag) {
			return flag, nil
		}
		return "", fmt.Errorf("%s has no install/jos-install", flag)
	}
	for _, d := range []string{filepath.Dir(exeDir), cwd, "/root/just-os"} {
		if d != "" && d != "." && has(d) {
			return d, nil
		}
	}
	return "", fmt.Errorf("cannot find the just-os repo (install/jos-install); use --repo DIR")
}

// KeymapFor maps an XKB layout to a console keymap the way install/jos-install
// does: the first kbd-model-map line whose 2nd column is the layout and whose
// 4th column is "-" gives column 1; else a keymap named like the layout; else us.
func KeymapFor(layout, kbdModelMap string, mapExists func(string) bool) string {
	for _, l := range strings.Split(kbdModelMap, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if len(f) >= 4 && f[1] == layout && f[3] == "-" {
			return f[0]
		}
	}
	if mapExists(layout) {
		return layout
	}
	return "us"
}
