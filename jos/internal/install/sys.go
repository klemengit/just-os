package install

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Sys is the real backend.
type Sys struct {
	Repo string
}

func (s *Sys) Disks() ([]Disk, error) {
	out, err := exec.Command("lsblk", "-J", "-b", "-o",
		"NAME,PATH,SIZE,TYPE,FSTYPE,LABEL,PARTLABEL,PARTTYPE,PARTN,MODEL,PKNAME,MOUNTPOINT").Output()
	if err != nil {
		return nil, fmt.Errorf("lsblk: %w", err)
	}
	src, _ := exec.Command("findmnt", "-no", "SOURCE", "/run/archiso/bootmnt").Output()
	return ParseLsblk(out, strings.TrimSpace(string(src)))
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s", name, strings.TrimSpace(string(out)))
	}
	return nil
}

// CheckESP mounts the boot partition read-only and looks at it.
func (s *Sys) CheckESP(esp string) (ESPInfo, error) {
	var info ESPInfo
	tmp, err := os.MkdirTemp("", "jos-esp")
	if err != nil {
		return info, err
	}
	defer os.Remove(tmp)
	if err := run("mount", "-o", "ro", "-t", "vfat", esp, tmp); err != nil {
		return info, err
	}
	defer exec.Command("umount", tmp).Run()
	var st syscall.Statfs_t
	if err := syscall.Statfs(tmp, &st); err != nil {
		return info, err
	}
	info.Free = int64(st.Bavail) * int64(st.Bsize)
	info.Size = int64(st.Blocks) * int64(st.Bsize)
	_, e1 := os.Stat(filepath.Join(tmp, "vmlinuz-linux"))
	_, e2 := os.Stat(filepath.Join(tmp, "limine.conf"))
	info.Kernel, info.Limine = e1 == nil, e2 == nil
	if ents, err := os.ReadDir(filepath.Join(tmp, "EFI")); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				info.Dirs = append(info.Dirs, e.Name())
			}
		}
	}
	if ents, err := os.ReadDir(tmp); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasPrefix(e.Name(), "vmlinuz") {
				info.Kernels = append(info.Kernels, e.Name())
			}
		}
	}
	return info, nil
}

// CheckLUKS opens the partition read-only, looks for the just-os subvolumes
// @ and @home at the top, lists the folders in @home and closes everything.
func (s *Sys) CheckLUKS(part, password string) ([]string, error) {
	const name = "jos-check"
	_ = exec.Command("cryptsetup", "close", name).Run() // a leftover from an earlier try
	open := exec.Command("cryptsetup", "open", "--readonly", "--key-file=-", part, name)
	open.Stdin = strings.NewReader(password)
	if err := open.Run(); err != nil {
		return nil, errors.New("Wrong password, or this is not an encrypted just-os disk.")
	}
	defer exec.Command("cryptsetup", "close", name).Run()
	tmp, err := os.MkdirTemp("", "jos-check")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp)
	// nologreplay: after a power loss the btrfs log is replayed at the next normal mount, not on this read-only one
	if err := run("mount", "-o", "ro,rescue=nologreplay,subvolid=5", "/dev/mapper/"+name, tmp); err != nil {
		return nil, errors.New("The password works, but this is not a just-os install (no btrfs system).")
	}
	defer exec.Command("umount", tmp).Run()
	for _, d := range []string{"@", "@home"} {
		if st, err := os.Stat(filepath.Join(tmp, d)); err != nil || !st.IsDir() {
			return nil, errors.New("The password works, but this is not a just-os install (no @ and @home).")
		}
	}
	ents, _ := os.ReadDir(filepath.Join(tmp, "@home"))
	var users []string
	for _, e := range ents {
		if e.IsDir() {
			users = append(users, e.Name())
		}
	}
	sort.Strings(users)
	return users, nil
}

func (s *Sys) Zones() []string {
	z := ListZones("/usr/share/zoneinfo")
	if len(z) == 0 {
		out, _ := exec.Command("timedatectl", "list-timezones").Output()
		for _, l := range strings.Fields(string(out)) {
			z = append(z, l)
		}
	}
	return z
}

func (s *Sys) Layouts() []Item {
	if b, err := os.ReadFile("/usr/share/X11/xkb/rules/base.lst"); err == nil {
		if l := ParseBaseLst(string(b)); len(l) > 0 {
			return l
		}
	}
	if b, err := os.ReadFile("/usr/share/systemd/kbd-model-map"); err == nil {
		return ParseKbdModelMap(string(b))
	}
	return nil
}

func (s *Sys) CfdiskCmd(disk string) *exec.Cmd {
	return exec.Command("sh", "-c", `cfdisk "$1"; partprobe "$1"; udevadm settle`, "sh", disk)
}

// splitLines splits on \n and \r, so progress bars that redraw one line come as many lines.
func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// Start runs bash <repo>/install/jos-install with the answers added to the environment.
func (s *Sys) Start(env []string) (*Job, error) {
	cmd := exec.Command("bash", filepath.Join(s.Repo, "install", "jos-install"))
	cmd.Env = append(os.Environ(), env...)
	cmd.Dir = s.Repo
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw // merged; Stdin stays /dev/null
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	lines := make(chan string, 64)
	code := 0
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		sc.Split(splitLines)
		for sc.Scan() {
			lines <- sc.Text()
		}
		io.Copy(io.Discard, pr)
		close(lines)
	}()
	done := make(chan struct{})
	go func() {
		err := cmd.Wait()
		pw.Close()
		switch {
		case err == nil:
		case cmd.ProcessState != nil:
			code = cmd.ProcessState.ExitCode()
			if code < 0 {
				code = 1
			}
		default:
			code = 1
		}
		close(done)
	}()
	return &Job{
		Lines: lines,
		Wait: func() int {
			<-done
			return code
		},
		Kill: func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		},
	}, nil
}

// offlineDir is the package folder of an offline ISO (JOS_OFFLINE_DIR replaces it).
func offlineDir() string {
	if d := os.Getenv("JOS_OFFLINE_DIR"); d != "" {
		return d
	}
	return "/opt/jos-offline"
}

// Offline says whether the ISO carries its packages: the folder holds a
// mirror of the Arch repos (install/make-offline).
func (s *Sys) Offline() bool {
	st, err := os.Stat(filepath.Join(offlineDir(), "repo", "core.db"))
	return err == nil && st.Mode().IsRegular()
}

func (s *Sys) Reboot() error { return exec.Command("systemctl", "reboot").Run() }

func (s *Sys) Loadkeys(layout string) string {
	data, _ := os.ReadFile("/usr/share/systemd/kbd-model-map")
	exists := func(name string) bool {
		found := false
		_ = filepath.WalkDir("/usr/share/kbd/keymaps", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() == name+".map.gz" {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
		return found
	}
	km := KeymapFor(layout, string(data), exists)
	_ = exec.Command("loadkeys", km).Run()
	return km
}

func (s *Sys) CurrentKeymap() string {
	b, _ := os.ReadFile("/etc/vconsole.conf")
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "KEYMAP="); ok && v != "" {
			return strings.Trim(v, `"'`)
		}
	}
	return "us"
}
