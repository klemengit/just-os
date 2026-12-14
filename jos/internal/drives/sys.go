package drives

import (
	"bytes"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"strings"
)

// Sys reads lsblk and acts through udisksctl (no root needed for removable drives).
type Sys struct {
	run runner // udisksctl; replaced in tests
}

func NewSys() *Sys { return &Sys{run: udisks} }

// flag accepts lsblk's booleans, which are true/false or "0"/"1" depending on the version.
type flag bool

func (f *flag) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	*f = s == "true" || s == "1"
	return nil
}

type node struct {
	Path     string  `json:"path"`
	Type     string  `json:"type"`
	Size     int64   `json:"size"`
	Hotplug  flag    `json:"hotplug"`
	RM       flag    `json:"rm"`
	Label    *string `json:"label"`
	Model    *string `json:"model"`
	Mount    *string `json:"mountpoint"`
	FSType   *string `json:"fstype"`
	Tran     *string `json:"tran"`
	Children []node  `json:"children"`
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

func (n node) part() Part {
	return Part{Path: n.Path, Label: str(n.Label), FSType: str(n.FSType), Size: n.Size, Mount: str(n.Mount)}
}

// withOpened returns the partition and, after it, the opened side of an
// unlocked encrypted partition (lsblk lists it as a child of type "crypt").
func (n node) withOpened() []Part {
	ps := []Part{n.part()}
	for _, c := range n.Children {
		if c.Type == "crypt" {
			p := c.part()
			p.Parent = n.Path
			ps = append(ps, p)
		}
	}
	return ps
}

// parse turns lsblk JSON into the removable drives: disks marked hotplug or
// removable, with media in them (an empty card reader has size 0).
func parse(data []byte) ([]Drive, error) {
	var out struct {
		Devices []node `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	var ds []Drive
	for _, n := range out.Devices {
		if n.Type != "disk" || !(bool(n.Hotplug) || bool(n.RM)) || n.Size == 0 {
			continue
		}
		d := Drive{Path: n.Path, Model: str(n.Model), Tran: str(n.Tran), Size: n.Size}
		for _, c := range n.Children {
			if c.Type == "part" {
				d.Parts = append(d.Parts, c.withOpened()...)
			}
		}
		if len(d.Parts) == 0 && str(n.FSType) != "" {
			d.Parts = append(d.Parts, n.withOpened()...) // filesystem on the whole drive
		}
		ds = append(ds, d)
	}
	return ds, nil
}

// NAME must stay: without it lsblk lists partitions beside their disk, not as
// its children, and parse finds no filesystems.
const columns = "NAME,PATH,TYPE,SIZE,HOTPLUG,RM,LABEL,MODEL,MOUNTPOINT,FSTYPE,TRAN"

func (s *Sys) Drives() ([]Drive, error) {
	out, err := exec.Command("lsblk", "-J", "-b", "-o", columns).Output()
	if err != nil {
		return nil, errors.New("lsblk failed: " + err.Error())
	}
	return parse(out)
}

var gdbusErr = regexp.MustCompile(`GDBus\.Error:[\w.]+: `)

// runner runs udisksctl with args and the bytes on its standard input (nil for
// none) and returns its output, or its message as the error.
type runner func(stdin []byte, args ...string) (string, error)

func udisks(stdin []byte, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("udisksctl", append(args, "--no-user-interaction")...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(gdbusErr.ReplaceAllString(stderr.String(), ""))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (s *Sys) Mount(dev string) (string, error) {
	out, err := s.run(nil, "mount", "-b", dev)
	if err != nil {
		return "", err
	}
	// "Mounted /dev/sdb1 at /run/media/u/STICK"
	if _, at, ok := strings.Cut(out, " at "); ok {
		return strings.TrimSuffix(at, "."), nil
	}
	return out, nil
}

func (s *Sys) Unmount(dev string) error {
	_, err := s.run(nil, "unmount", "-b", dev)
	return err
}

// Unlock opens a LUKS partition. The passphrase goes to udisksctl on its
// standard input (--key-file /dev/stdin), exactly as given: no newline is
// added, and it is in no argument, so `ps` and the logs never show it.
func (s *Sys) Unlock(dev string, pass []byte) (string, error) {
	out, err := s.run(pass, "unlock", "-b", dev, "--key-file", "/dev/stdin")
	if err != nil {
		m := err.Error()
		if strings.Contains(m, "Operation not permitted") || strings.Contains(m, "ncorrect passphrase") {
			return "", ErrPassphrase
		}
		return "", err
	}
	// "Unlocked /dev/sdb1 as /dev/dm-0."
	if _, as, ok := strings.Cut(out, " as "); ok {
		return strings.TrimSuffix(strings.TrimSpace(as), "."), nil
	}
	return "", errors.New("unlocked, but udisksctl did not say where: " + out)
}

func (s *Sys) Lock(dev string) error {
	_, err := s.run(nil, "lock", "-b", dev)
	return err
}

func (s *Sys) PowerOff(disk string) error {
	_, err := s.run(nil, "power-off", "-b", disk)
	return err
}
